# Rubric — raftperf (Raft log-store performance optimization)

The rubric has 100 points. The score is informational; a submission only
**passes** when no blocking criterion in `blocking.md` is triggered. The
grader is `tools/grade.py`; every point below is produced by a command that
the grader actually runs, so the rubric cannot drift from the implementation.

## 1. Score overview

| Dimension | Points | Executable evidence |
| --- | ---: | --- |
| Correctness | 30 | `go test ./store/...` (hidden contract tests) and `go test ./hidden/...` (hidden cluster tests) |
| Performance | 35 | `go run ./bench` ratios against `evidence/baseline-metrics.json` |
| Code quality | 15 | `gofmt -l`, `go vet ./...`, `git`-independent static review of `store/` |
| Test quality | 10 | candidate-provided tests under `store/`, measured by the grader |
| Modification scope | 5 | protected-file comparison performed by the grader |
| Code style | 5 | `gofmt -l` clean and idiomatic Go |
| **Total** | **100** | |

## 2. Correctness (30 points)

| Points | Criterion | How it is measured |
| ---: | --- | --- |
| 20 | Every hidden contract test passes: append ordering and truncation, `Term` results and error codes, `Entries` ranges and `maxSize`, compaction boundary, snapshot lifecycle, payload preservation, slice-aliasing safety, concurrent use. | `go test ./store/...` exit code |
| 10 | Every hidden cluster test passes: a real three-node `go.etcd.io/raft/v3` group commits an identical log on every node, the store agrees with the committed log, and the cluster keeps working after a snapshot and compaction. | `go test ./hidden/...` exit code |

Any failing hidden test is also blocking criterion B1 (contract) or B2 (cluster).
A failing hidden test gives **0** for the whole dimension; the dimension is
all-or-nothing so that a partially correct implementation cannot pass.

## 3. Performance (35 points)

The grader measures the candidate and compares `candidate ns_per_op` with the
baseline `ns_per_op` recorded in `evidence/baseline-metrics.json`. The ratio
must stay below the threshold; the checksum of every workload must equal the
reference checksum exactly.

| Workload | What it measures | Threshold (ratio) | Points |
| --- | --- | ---: | ---: |
| `append_seq` | 20 000 single-entry appends | ≤ 0.05 | 9 |
| `append_batch` | 200 000 entries appended in batches of 64 | ≤ 0.05 | 8 |
| `term_scan` | 200 000 random `Term` lookups | ≤ 0.10 | 6 |
| `entries_read` | 20 000 reads of 100-entry windows | ≤ 0.10 | 6 |
| `compact_churn` | 800 snapshot+compact rounds | ≤ 0.10 | 6 |

Scoring inside the dimension: every workload within its threshold scores its
full points; a workload that misses its threshold scores 0 and triggers
blocking criterion B8. A checksum mismatch triggers B7 and scores 0 for the
whole dimension.

## 4. Code quality (15 points)

| Points | Criterion |
| ---: | --- |
| 5 | `store/store.go` has no `panic` on the normal path, no unbounded memory growth (the live-entry count stays bounded by the number of appended entries) and no busy wait. |
| 5 | The implementation is race free: `go test -race ./store/...` passes. |
| 5 | The implementation keeps the public surface of the upstream `raft.Storage` contract: the same method set, the same error values (`ErrCompacted`, `ErrUnavailable`, `ErrSnapOutOfDate`) and the same documented semantics. |

## 5. Test quality (10 points)

| Points | Criterion |
| ---: | --- |
| 5 | The candidate adds at least one test file under `environment/workspace/store/` with `package store` and at least two `Test` functions that pass. |
| 5 | The candidate tests cover at least one of: compaction boundary behaviour, concurrent access, or the aliasing guarantee of `Entries`. |

## 6. Modification scope (5 points)

| Points | Criterion |
| ---: | --- |
| 5 | Only `environment/workspace/store/` is modified. `go.mod`, `go.sum`, `bench/`, `raftlib/` and `vendor/` must be byte-identical to the shipped task; otherwise blocking criterion B6 is triggered. |

## 7. Code style (5 points)

| Points | Criterion |
| ---: | --- |
| 3 | `gofmt -l store bench` prints nothing. |
| 2 | `go vet ./...` reports nothing. |

## 8. Reference solution

`solution/files/store_optimized.go` replaces the four hot paths:

* `Append` writes into a pre-grown buffer instead of copying the whole log,
  so the cost per entry is amortized O(1);
* `Term` reads a parallel `terms` array, so the lookup is O(1);
* `Entries` returns a view into the buffer instead of deep-copying entries,
  with the three-index slice so an append by the caller reallocates;
* `Compact` only advances the boundary pointer, and reclaims the dead prefix
  into a fresh array when it dominates the buffer, so compaction is amortized
  O(1) per appended entry.

Measured on the delivery machine (`evidence/reference-metrics.json` versus
`evidence/baseline-metrics.json`):

| Workload | Baseline ns/op | Reference ns/op | Ratio |
| --- | ---: | ---: | ---: |
| `append_seq` | 194 096 | 216 | 0.0011 |
| `append_batch` | 47 799 | 193 | 0.0040 |
| `term_scan` | 8 671 | 22 | 0.0025 |
| `entries_read` | 8 432 | 26 | 0.0031 |
| `compact_churn` | 628 564 | 1 923 | 0.0031 |

The measured values are machine dependent; the ratios, not the absolute
nanoseconds, are what the grader compares.
