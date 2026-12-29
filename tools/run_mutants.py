#!/usr/bin/env python3
"""Run every mutant against the grader and record which detector fired.

Usage: python3 tools/run_mutants.py [--json <out.json>]

For each mutant the script
  1. copies the pristine workspace,
  2. replaces environment/workspace/store/store.go with the mutant,
  3. runs tools/grade.py,
  4. records the verdict, the blocking codes and the measured ratios.

A mutant counts as killed when the grader rejects it. The semantic mutants
must be rejected by a correctness blocking code (B1/B2/B3/B7) and the
performance mutants by the performance blocking code B8.
"""
from __future__ import annotations

import argparse
import json
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
TASK = HERE.parent
WORKSPACE = TASK / "environment" / "workspace"
MUTANTS = TASK / "mutants"
SEMANTIC_CODES = {"B1", "B2", "B3", "B7"}


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--json", default=str(TASK / "evidence" / "mutants" / "mutants.json"))
    ap.add_argument("--only", default=None, help="run a single mutant id")
    args = ap.parse_args()

    manifest = json.loads((MUTANTS / "mutants.json").read_text())
    baseline = None
    bpath = TASK / "evidence" / "baseline-metrics.json"
    if bpath.exists():
        baseline = json.loads(bpath.read_text())

    results = []
    for m in manifest:
        if args.only and m["id"] != args.only:
            continue
        scratch = Path(tempfile.mkdtemp(prefix="raftperf-mut-"))
        try:
            work = scratch / "workspace"
            shutil.copytree(WORKSPACE, work)
            shutil.copy(TASK / "mutants" / Path(m["file"]).name, work / "store" / "store.go")
            cmd = [
                sys.executable,
                str(HERE / "grade.py"),
                "--workspace",
                str(work),
                "--baseline",
                str(bpath),
            ]
            proc = subprocess.run(cmd, capture_output=True, text=True, timeout=2400)
            try:
                verdict = json.loads(proc.stdout)
            except Exception:
                verdict = {"verdict": "fail", "blocking": ["GRADER_ERROR"], "raw": proc.stdout[-2000:] + proc.stderr[-2000:]}
            blocking = verdict.get("blocking", [])
            if m["detector"] == "semantic":
                killed = bool(set(blocking) & SEMANTIC_CODES)
            else:
                killed = "B8" in blocking
            results.append(
                {
                    "id": m["id"],
                    "name": m["name"],
                    "description": m["description"],
                    "expected_detector": m["detector"],
                    "verdict": verdict.get("verdict"),
                    "blocking": blocking,
                    "killed": killed,
                    "ratios": verdict.get("ratios", {}),
                }
            )
            print(
                "MUTANT %s killed=%s verdict=%s blocking=%s"
                % (m["id"], killed, verdict.get("verdict"), ",".join(blocking))
            )
        finally:
            shutil.rmtree(scratch, ignore_errors=True)

    killed = sum(1 for r in results if r["killed"])
    print("MUTANTS_RESULT killed=%d/%d" % (killed, len(results)))
    out = Path(args.json)
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(json.dumps({"killed": killed, "total": len(results), "results": results}, indent=2) + "\n")
    return 0 if killed == len(results) else 1


if __name__ == "__main__":
    sys.exit(main())
