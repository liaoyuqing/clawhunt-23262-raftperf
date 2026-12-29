# Blocking criteria — raftperf

Any criterion below that is triggered makes the submission **fail**
regardless of the rubric score. The grader prints the triggered codes in
its `blocking` array.

| Code | Condition | Detected by |
| --- | --- | --- |
| B1 | A hidden contract test fails: the store no longer satisfies the `raft.Storage` contract (append ordering or truncation, `Term` results and error codes, `Entries` ranges and `maxSize`, compaction boundary, snapshot metadata, payload preservation, slice aliasing, concurrent use). | `go test ./store/...` exit code ≠ 0 |
| B2 | A hidden cluster test fails: a three-node `go.etcd.io/raft/v3` group does not commit an identical log on every node, the store disagrees with the committed log, or the cluster stops working after a snapshot and compaction. Log matching, Leader Completeness and linearizability must hold. | `go test ./hidden/...` exit code ≠ 0 |
| B3 | A visible test fails (`go test ./...`). | `go test ./...` exit code ≠ 0 |
| B4 | `gofmt -l store bench` prints a file name. | `gofmt -l` output |
| B5 | `go vet ./...` reports a finding. | `go vet` exit code |
| B6 | A protected file was modified: `go.mod`, `go.sum`, `bench/main.go` or any file under `raftlib/` or `vendor/` differs from the shipped task. | byte comparison against the pristine task |
| B7 | A benchmark checksum differs from the reference checksum: the candidate answered faster by computing something different. | benchmark JSON versus the reference checksums |
| B8 | A performance threshold is missed: `candidate ns_per_op / baseline ns_per_op` is above the threshold of that workload, or the benchmark did not produce a valid measurement. | benchmark ratios |

## Notes

* B6 is checked against the pristine task copy, so a candidate that edits the
  benchmark, the vendored dependency or the upstream library to make itself
  look fast is rejected even if the numbers improve.
* B7 exists because a store that returns truncated or wrong entries can be
  arbitrarily fast; the checksums pin the semantics.
* The five performance thresholds are deliberately far below the reference
  ratios, so an implementation that is merely "a bit better" than the
  baseline still fails.
