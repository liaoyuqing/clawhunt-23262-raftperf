# raftperf — Raft log-store performance-optimization task

This directory is the environment of the Harbor-style task
`raftperf-etcdraft-14249`: optimize the in-memory Raft log store of a real
etcd-io/raft based cluster.

## Layout

| Path | Purpose |
| --- | --- |
| `environment/workspace/store/` | **The only editable package.** Implements the `raft.Storage` interface. |
| `environment/workspace/raftlib/` | Upstream `go.etcd.io/raft/v3` v3.6.0 (Apache-2.0), read-only. |
| `environment/workspace/bench/` | Deterministic benchmark harness used by the verifier. |
| `environment/workspace/vendor/` | Vendored dependencies so the workspace builds offline. |
| `solution/solve.sh` | Reference solution installer. |
| `solution/files/store_optimized.go` | Reference implementation. |
| `tests/hidden/` | Black-box contract and cluster tests (not copied into the workspace). |
| `tests/test.sh` | Harbor entry point: baseline, reference and candidate grading. |
| `rubric.md`, `blocking.md` | Grading rubric and blocking criteria. |
| `mutants/` | Broken variants used to prove the grader rejects wrong solutions. |
| `tools/` | Grading, calibration and evidence scripts. |
| `evidence/` | Real measurement logs of this delivery. |
