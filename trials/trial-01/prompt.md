You are solving a coding task independently as a model trial for a benchmark task.

Work ONLY inside the trial workspace directory (the `workspace` folder next to this file).

Do not read, list, search or copy anything outside that directory. No reference
solution, no grader, no hidden tests and no other trial are provided or permitted.
Do not commit or push anything. Do not modify files outside the workspace.

Your workspace contains exactly what the task agent sees:
  store/store.go       the in-memory Raft log store you must optimize
  store/store_test.go  a smoke test
  raftlib/             the upstream go.etcd.io/raft v3.6.0 source (read-only)
  go.mod, go.sum       module definition (go.etcd.io/raft/v3 -> ./raftlib)

Toolchain: a Go 1.23 toolchain is available. If "go" is not on PATH, use:
  (add your Go 1.23 toolchain bin directory to PATH; GOROOT may need to be set to the toolchain root)
Do not edit go.mod or go.sum. Build and test with:
  go build ./...
  go test ./store/...

TASK INSTRUCTION
----------------
See the full instruction in the task package file instruction.md; it is reproduced below verbatim.

# raftperf — optimize the Raft log store

## Context

`environment/workspace/raftlib` is the upstream `go.etcd.io/raft/v3` release
v3.6.0 (Apache-2.0, commit `f35a022`), the consensus library used by etcd.
It is **read-only**: do not modify anything under `raftlib/`.

The package `environment/workspace/store` holds `LogStore`, the in-memory
`raft.Storage` implementation that this exercise is about. Its semantics follow
`raftlib/storage.go` (the upstream `MemoryStorage`), but the shipped
implementation is deliberately naive:

* `Append` copies the whole extant log on every call, so appending *n*
  entries costs O(n²) in total;
* `Term` scans the whole log linearly;
* `Entries` deep-copies every entry it returns;
* `Compact` copies the whole remaining log.

## Goal

Make `LogStore` fast while keeping its observable behaviour **exactly** the
same. The cluster built on top of it is a three-node Raft group, so a change
that breaks log matching, the Leader Completeness property or linearizability
fails the hidden cluster tests.

## Allowed edits

* `environment/workspace/store/store.go` — the implementation.
* You may add files under `environment/workspace/store/` (for example
  `store/candidate_test.go` with your own `package store` tests).

Everything else is protected: `raftlib/`, `bench/`, `vendor/`, `go.mod`,
`go.sum`. Any modification outside `store/` is a blocking violation.

## Performance targets

The verifier runs the deterministic benchmark in `environment/workspace/bench`
and compares the candidate against the shipped baseline. The thresholds are
ratios of candidate ns/op to baseline ns/op, measured on the same machine in
the same process layout:

| Workload | What it measures | Required ratio (candidate / baseline) |
| --- | --- | --- |
| `append_seq` | 20 000 single-entry appends | ≤ 0.05 |
| `append_batch` | 200 000 entries appended in batches of 64 | ≤ 0.05 |
| `term_scan` | 200 000 random `Term` lookups over a 20 000-entry log | ≤ 0.10 |
| `entries_read` | 20 000 reads of 100-entry windows | ≤ 0.10 |
| `compact_churn` | 800 snapshot+compact rounds over a 40 000-entry log | ≤ 0.10 |

Every workload also reports a checksum over the observed values. The
checksums must match the reference values exactly, so an implementation that
answers faster by returning wrong data fails.

## Behaviour that must not change

1. `Append` accepts entries whose `Index` continues the log, replaces the tail
   when a conflicting `Index` arrives, and ignores entries that are already
   compacted.
2. `Entries(lo, hi, maxSize)` returns the entries in `[lo, hi)`, returns
   `ErrCompacted` when `lo` is at or below the compaction boundary, returns at
   least one entry when `maxSize` is small, and limits the result by
   `maxSize`.
3. A slice returned by `Entries` must not change when the store is mutated
   afterwards; the caller may append to it without corrupting the store.
4. `Term` returns the term of the given index, `ErrCompacted` below the
   boundary and `ErrUnavailable` above the last index.
5. `Compact` advances the boundary, `FirstIndex` becomes `boundary + 1` and
   compacted indexes report `ErrCompacted`.
6. `CreateSnapshot` records the term of the snapshot index; `ApplySnapshot`
   resets the log to the snapshot index.
7. `LastIndex` reports the index of the last live entry.
8. All methods are safe for concurrent use.

## Build and run

The workspace is offline: dependencies are vendored under `vendor/`.

```sh
cd environment/workspace
go build ./...
go test ./store/...
go run ./bench
```

`go run ./bench` prints one line per workload with the measured `ns_per_op`,
the operation count, a checksum and the allocated bytes. The grader compares
the same numbers against the thresholds above.

## How you are graded

* The hidden contract tests (`tests/hidden/store_contract_test.go`) are copied
  into `environment/workspace/store/` and must pass.
* The hidden cluster tests (`tests/hidden/cluster_test.go`) drive a real
  three-node Raft group on top of your `LogStore` and must pass.
* The performance thresholds above are measured on the final tree.
* `gofmt -l` on `store/` must print nothing.
* `go vet ./...` must report nothing.

See `rubric.md` for the full scoring rubric and `blocking.md` for the
conditions that fail a submission outright.


EXTRA NOTES FOR THE TRIAL
-------------------------
The grading benchmark harness (bench/) is not part of your workspace, but the
five workloads it measures are described in the instruction: append_seq,
append_batch, term_scan, entries_read and compact_churn, each with a target
ratio of candidate ns/op over the baseline ns/op.

When you are done, reply with a concise summary:
  - the approach you took and the files you changed,
  - the tests you ran and their real results (pass/fail counts, exit codes),
  - any timing numbers you measured yourself,
  - anything you were unsure about.
Do not paste large file contents.
