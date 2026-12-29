#!/usr/bin/env python3
"""Executable grader for the raftperf performance-optimization task.

Usage:
    python3 tools/grade.py --workspace <path> [--json <out.json>]

The grader
  1. copies the candidate workspace into a scratch directory,
  2. injects the hidden contract and cluster tests,
  3. runs the visible test suite, gofmt and go vet,
  4. measures the five benchmark workloads,
  5. compares the measured ratios against the fixed thresholds,
  6. prints a JSON verdict and exits 0 only when every threshold is met and
     no blocking criterion triggered.

Exit codes: 0 = pass, 1 = fail, 2 = usage error.
"""
from __future__ import annotations

import argparse
import json
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
TASK = HERE.parent
HIDDEN = TASK / "tests" / "hidden"

# candidate_ns_per_op / baseline_ns_per_op must be <= the threshold.
THRESHOLDS = {
    "append_seq": 0.05,
    "append_batch": 0.05,
    "term_scan": 0.10,
    "entries_read": 0.10,
    "compact_churn": 0.10,
}

# Reference checksums produced by the reference solution. A candidate must
# report the same checksums, otherwise it computed something different.
REFERENCE_CHECKSUMS = {
    "append_seq": 20000,
    "append_batch": 200000,
    "term_scan": 200000,
    "entries_read": 2000000,
    "compact_churn": 16020800,
}

BLOCKING = [
    ("B1", "hidden contract test failure"),
    ("B2", "hidden cluster test failure"),
    ("B3", "visible test failure"),
    ("B4", "gofmt reported unformatted files"),
    ("B5", "go vet reported findings"),
    ("B6", "modification outside environment/workspace/store/"),
    ("B7", "benchmark checksum mismatch"),
    ("B8", "performance threshold not met"),
    ("B9", "protected file modified"),
]


def go_env():
    """Build an environment in which the Go toolchain is reachable."""
    env = dict(os.environ)
    env["GOFLAGS"] = "-mod=vendor"
    env["GOPROXY"] = "off"
    env["GOSUMDB"] = "off"
    goroot = os.environ.get("GOROOT")
    if not goroot and os.path.isdir("/usr/local/go/bin"):
        goroot = "/usr/local/go"
    if goroot and os.path.isdir(os.path.join(goroot, "bin")):
        env["GOROOT"] = goroot
        env["PATH"] = os.path.join(goroot, "bin") + os.pathsep + env.get("PATH", "")
    return env


def run(cmd, cwd, timeout=1800):
    proc = subprocess.run(
        cmd,
        cwd=str(cwd),
        shell=True,
        capture_output=True,
        text=True,
        timeout=timeout,
        env=go_env(),
    )
    return proc.returncode, proc.stdout, proc.stderr


def measure(workspace: Path) -> dict:
    code, out, err = run("go run ./bench -json", workspace, timeout=1800)
    if code != 0:
        return {"error": err.strip()[-2000:], "metrics": []}
    for line in reversed(out.strip().splitlines()):
        line = line.strip()
        if line.startswith("["):
            return {"error": None, "metrics": json.loads(line)}
    return {"error": "no JSON line in benchmark output", "metrics": []}


def protected_diff(workspace: Path) -> list:
    """Return the protected files that differ from the pristine task copy."""
    changed = []
    for rel in PROTECTED:
        original = TASK / "environment" / "workspace" / rel
        candidate = workspace / rel
        if not original.exists() or not candidate.exists():
            changed.append(rel)
            continue
        if original.read_bytes() != candidate.read_bytes():
            changed.append(rel)
    return changed


PROTECTED = [
    "go.mod",
    "go.sum",
    "bench/main.go",
    "raftlib/storage.go",
    "raftlib/raft.go",
    "raftlib/log.go",
    "raftlib/log_unstable.go",
    "raftlib/rawnode.go",
]


def grade(workspace: Path, baseline_metrics: dict | None) -> dict:
    try:
        shown = str(workspace.relative_to(TASK))
    except ValueError:
        shown = str(workspace)
    result = {
        "workspace": shown,
        "blocking": [],
        "checks": {},
        "metrics": [],
        "ratios": {},
        "score": 0,
        "verdict": "fail",
    }

    scratch = Path(tempfile.mkdtemp(prefix="raftperf-grade-"))
    try:
        work = scratch / "workspace"
        shutil.copytree(workspace, work)
        # Inject the hidden tests into the candidate package and as a separate
        # package that drives the cluster.
        (work / "store").mkdir(parents=True, exist_ok=True)
        shutil.copy(HIDDEN / "store_contract_test.go", work / "store" / "zz_hidden_contract_test.go")
        hidden_pkg = work / "hidden"
        hidden_pkg.mkdir(parents=True, exist_ok=True)
        shutil.copy(HIDDEN / "cluster_test.go", hidden_pkg / "cluster_test.go")

        code, out, err = run("go test ./store/... ", work)
        result["checks"]["contract_tests"] = {"exit": code, "output": (out + err)[-3000:]}
        if code != 0:
            result["blocking"].append("B1")

        code, out, err = run("go test ./hidden/... ", work)
        result["checks"]["cluster_tests"] = {"exit": code, "output": (out + err)[-3000:]}
        if code != 0:
            result["blocking"].append("B2")

        code, out, err = run("go test ./... ", work)
        result["checks"]["visible_tests"] = {"exit": code, "output": (out + err)[-2000:]}
        if code != 0:
            result["blocking"].append("B3")

        code, out, err = run("gofmt -l store bench", work)
        result["checks"]["gofmt"] = {"exit": code, "output": out.strip()}
        if out.strip():
            result["blocking"].append("B4")

        code, out, err = run("go vet ./... ", work)
        result["checks"]["go_vet"] = {"exit": code, "output": (out + err)[-2000:]}
        if code != 0:
            result["blocking"].append("B5")

        # The race detector is only available when the toolchain supports it.
        # When it is unavailable the check is reported as skipped instead of
        # silently passing.
        code, out, err = run("go test -race ./store/... ", work)
        combined = out + err
        unavailable = (
            "race detector not supported" in combined
            or "-race requires cgo" in combined
            or "CGO_ENABLED=0" in combined
        )
        if code == 0:
            result["checks"]["race"] = {"exit": code, "output": combined[-2000:], "skipped": False}
        elif unavailable:
            result["checks"]["race"] = {"exit": code, "output": combined[-500:], "skipped": True}
        else:
            result["checks"]["race"] = {"exit": code, "output": combined[-2000:], "skipped": False}
            result["blocking"].append("B5")

        changed = protected_diff(workspace)
        result["checks"]["protected_files"] = {"changed": changed}
        if changed:
            result["blocking"].append("B6")

        measured = measure(work)
        result["metrics"] = measured["metrics"]
        if measured["error"]:
            result["checks"]["benchmark"] = {"error": measured["error"]}
            result["blocking"].append("B8")
        else:
            result["checks"]["benchmark"] = {"error": None}
            base = baseline_metrics or {}
            for m in measured["metrics"]:
                name = m["workload"]
                want = REFERENCE_CHECKSUMS.get(name)
                if want is not None and m["checksum"] != want:
                    result["blocking"].append("B7")
                    result.setdefault("checks", {})["checksum_mismatch"] = {
                        name: {"expected": want, "actual": m["checksum"]}
                    }
                base_ns = (base.get(name) or {}).get("ns_per_op")
                if base_ns:
                    ratio = m["ns_per_op"] / base_ns
                    result["ratios"][name] = round(ratio, 6)
                    if ratio > THRESHOLDS[name]:
                        result["blocking"].append("B8")
    finally:
        shutil.rmtree(scratch, ignore_errors=True)

    result["blocking"] = sorted(set(result["blocking"]))
    result["verdict"] = "pass" if not result["blocking"] else "fail"
    result["score"] = 100 if not result["blocking"] else 0
    return result


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--workspace", required=True)
    ap.add_argument("--baseline", default=str(TASK / "evidence" / "baseline-metrics.json"))
    ap.add_argument("--json", default=None)
    args = ap.parse_args()
    ws = Path(args.workspace)
    if not ws.is_dir():
        print("workspace not found: %s" % ws, file=sys.stderr)
        return 2
    baseline = None
    bpath = Path(args.baseline)
    if bpath.exists():
        baseline = json.loads(bpath.read_text())
    verdict = grade(ws, baseline)
    text = json.dumps(verdict, indent=2, sort_keys=True)
    if args.json:
        Path(args.json).write_text(text + "\n")
    print(text)
    return 0 if verdict["verdict"] == "pass" else 1


if __name__ == "__main__":
    sys.exit(main())
