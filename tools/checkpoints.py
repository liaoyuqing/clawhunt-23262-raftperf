#!/usr/bin/env python3
"""Checkpoint script for the raftperf task package.

Runs every stage of the delivery pipeline and prints one line per stage:

  C0  package layout
  C1  baseline compiles and the visible tests pass
  C2  baseline fails the performance thresholds
  C3  reference solution passes the grader
  C4  all mutants are rejected
  C5  hygiene scan is clean

Exit code 0 means every checkpoint passed.
"""
from __future__ import annotations

import json
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
TASK = HERE.parent
WORKSPACE = TASK / "environment" / "workspace"


def sh(cmd, cwd=TASK, timeout=3000):
    proc = subprocess.run(cmd, cwd=str(cwd), shell=True, capture_output=True, text=True, timeout=timeout)
    return proc.returncode, proc.stdout, proc.stderr


def check(name, ok, detail=""):
    print("%s %s %s" % (name, "PASS" if ok else "FAIL", detail))
    return bool(ok)


def main() -> int:
    results = []

    required = [
        "README.md", "instruction.md", "task.toml", "rubric.md", "blocking.md",
        "LICENSE", "sources.csv", "sources-and-licenses.md",
        "environment/Dockerfile", "environment/workspace/go.mod",
        "environment/workspace/store/store.go", "environment/workspace/bench/main.go",
        "environment/workspace/raftlib/LICENSE", "environment/workspace/raftlib/UPSTREAM-PROVENANCE.json",
        "solution/solve.sh", "solution/files/store_optimized.go",
        "tests/test.sh", "tests/hidden/store_contract_test.go", "tests/hidden/cluster_test.go",
        "tools/grade.py", "tools/make_mutants.py", "tools/run_mutants.py",
        "mutants/mutants.json", "evidence/baseline-metrics.json", "evidence/reference-metrics.json",
    ]
    missing = [p for p in required if not (TASK / p).exists()]
    results.append(check("C0", not missing, "missing=%s" % missing if missing else "all files present"))

    code, out, err = sh("go build ./... && go test ./store/...", WORKSPACE)
    results.append(check("C1", code == 0, "exit=%d" % code))

    code, out, err = sh("python3 tools/grade.py --workspace environment/workspace", TASK)
    verdict = json.loads(out) if out.strip().startswith("{") else {"verdict": "error"}
    results.append(check("C2", verdict.get("verdict") == "fail" and "B8" in verdict.get("blocking", []),
                         "verdict=%s blocking=%s" % (verdict.get("verdict"), verdict.get("blocking"))))

    scratch = Path(tempfile.mkdtemp(prefix="raftperf-check-"))
    try:
        work = scratch / "workspace"
        shutil.copytree(WORKSPACE, work)
        shutil.copy(TASK / "solution" / "files" / "store_optimized.go", work / "store" / "store.go")
        code, out, err = sh("python3 tools/grade.py --workspace %s" % work, TASK)
        verdict = json.loads(out) if out.strip().startswith("{") else {"verdict": "error"}
        results.append(check("C3", verdict.get("verdict") == "pass",
                             "verdict=%s blocking=%s" % (verdict.get("verdict"), verdict.get("blocking"))))
    finally:
        shutil.rmtree(scratch, ignore_errors=True)

    code, out, err = sh("python3 tools/run_mutants.py", TASK)
    results.append(check("C4", "MUTANTS_RESULT killed=12/12" in out, out.strip().splitlines()[-1] if out.strip() else ""))

    code, out, err = sh("bash evidence/hygiene-scan.sh", TASK)
    results.append(check("C5", code == 0 and "HYGIENE_RESULT all_ok=True" in out, ""))

    passed = sum(1 for r in results if r)
    print("CHECKPOINT_RESULT passed=%d/%d" % (passed, len(results)))
    return 0 if passed == len(results) else 1


if __name__ == "__main__":
    sys.exit(main())
