# Sources, licences and rights — raftperf

## 1. Upstream code that the task is built on

| Item | Value |
| --- | --- |
| Project | `go.etcd.io/raft/v3` (the etcd Raft consensus library) |
| Upstream repository | https://github.com/etcd-io/raft |
| Release | `v3.6.0` |
| Upstream commit | `f35a022` (full SHA recorded in `environment/workspace/raftlib/UPSTREAM-PROVENANCE.json`) |
| Upstream commit date | 2025-02-05 |
| Licence | Apache License 2.0 — the original text is kept verbatim at `environment/workspace/raftlib/LICENSE` |
| Module requirement | Go 1.23 (`toolchain go1.23.6`) |
| Use in this task | The library provides the Raft state machine (`raft.RawNode`) and the `raft.Storage` interface that the exercise optimizes. The candidate may **not** modify anything under `raftlib/`. |

The upstream tree under `environment/workspace/raftlib/` is imported verbatim from
the `v3.6.0` tag (only the line endings were normalised to LF). The file
`environment/workspace/raftlib/UPSTREAM-PROVENANCE.json` records the
repository, the tag, the commit and the licence.

## 2. Code that this task adds

| Item | Author | Licence |
| --- | --- | --- |
| `environment/workspace/store/store.go` (the baseline) | this task | MIT (see `LICENSE`) |
| `environment/workspace/bench/main.go` (the benchmark harness) | this task | MIT |
| `environment/workspace/store/store_test.go` | this task | MIT |
| `solution/files/store_optimized.go` (the reference solution) | this task | MIT |
| `solution/solve.sh` | this task | MIT |
| `tests/hidden/store_contract_test.go`, `tests/hidden/cluster_test.go` | this task | MIT |
| `tools/grade.py`, `tools/make_mutants.py`, `tools/run_mutants.py` | this task | MIT |
| `mutants/m*.go` | this task | MIT |
| `instruction.md`, `rubric.md`, `blocking.md`, `task.toml`, `README.md` | this task | MIT |
| `evidence/*` | this task | MIT |

Everything that is not the upstream Apache-2.0 tree is original work of this
task and is released under the MIT licence in `LICENSE`.

## 3. Vendored dependencies

The workspace vendors the transitive dependencies of the upstream module so
that the task builds and runs offline. The vendored tree keeps the licence of
each project:

| Module | Version | Licence |
| --- | --- | --- |
| `github.com/gogo/protobuf` | v1.3.2 | BSD-3-Clause |
| `github.com/golang/protobuf` | v1.5.4 | BSD-3-Clause |
| `google.golang.org/protobuf` | v1.33.0 | BSD-3-Clause |

The vendored files are unmodified upstream releases; their licence headers and
notice files are kept in place inside `environment/workspace/vendor/`.

## 4. Build environment

| Item | Version | Licence |
| --- | --- | --- |
| Go toolchain | 1.23 (image `golang:1.23-bookworm`, pinned by digest in `environment/Dockerfile`) | BSD-3-Clause (Go) |
| Debian base | bookworm | various, see the Debian copyright files in the image |

## 5. Data and privacy

* All data used by the benchmark and the tests is **synthesised in-process**
  from a fixed seed (23262). There is no real production data, no user data,
  no personal information and no credential of any kind in this task.
* The task runs offline (`network = "none"` in `task.toml`, `GOPROXY=off` at
  build time) and never contacts an external service.
* The cluster test runs three Raft nodes inside one process with an in-memory
  transport; no socket is opened.

## 6. Rights granted to the customer

Copyright in the task-specific material is held by the author of this task.
The MIT licence in `LICENSE` permits use, modification, redistribution and
commercial use. In addition, the author grants the customer the right to use
the delivered material — including the upstream Apache-2.0 tree and the
vendored BSD-3-Clause dependencies — **for AI model training, evaluation and
benchmark construction**, and to modify and redistribute it as part of a
benchmark or an evaluation set. The Apache-2.0 and BSD-3-Clause licences
already grant those rights; the task-specific MIT material is granted the
same.

No third-party content beyond the open-source components listed above is
included, and no component is used in a way that violates its licence.
