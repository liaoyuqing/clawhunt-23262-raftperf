# Independent model trial — trial-01

## Setup

* A fresh subagent (`delivery-23262-trial-1`) was given only the trial workspace
  (`trials/trial-01/workspace`, a pristine copy of the candidate-visible
  files: `store/store.go`, `store/store_test.go`, `go.mod`, `go.sum`,
  `raftlib/`). It did not see `bench/main.go`, `tests/hidden/`, the reference
  solution or the grader. The prompt is in `prompt.md` (portable copy; the
  sent prompt also carried the absolute workspace path and toolchain hint).
* Model route: the session default at launch time; the runtime reported a
  model-failover event during the run (the subagent ran on the fallback route
  `opencode2738215720/deepseek-v4.1-flash`).
* Attempts: **1**. Result below is the raw outcome.

## What the trial produced

* `workspace/store/store.go` — 153 insertions / 38 deletions against the
  baseline (`store.diff`). Approach: amortized O(1) in-place `Append` with a
  full slice expression on the conflicting-tail path, O(1) `Term` via a
  parallel `sizes` prefix-sum array with binary search for `maxSize`, O(1)
  `Compact` reslice, lazy init for direct construction.
* `workspace/store/trial_diff_test.go` — 16 712 bytes: a copy of the baseline
  implementation plus an 8 000-step randomised differential test, a direct
  construction test and a single-writer/multi-reader concurrency test.

## Verdict (official grader, full candidate workspace)

`tools/grade.py` on a copy of the task workspace with the trial store and
the trial test file: **FAIL, blocking B1 + B3**, score 0.

* `go test ./store/...` panics inside the trial's own
  `TestTrialConcurrentUse`: its six reader goroutines call
  `s.Entries(1, 2, ^uint64(0))` before the writer has appended entry 1, and
  the store (correctly, mirroring the baseline) panics `entries hi out of
  bound`. This is a race in the trial's own test, not in the grader.
* The hidden cluster tests passed; `gofmt`, `go vet`, and the protected-file
  check passed.
* Performance ratios (all within thresholds): `append_seq` 0.00251,
  `append_batch` 0.023928, `term_scan` 0.057698, `entries_read` 0.006013,
  `compact_churn` 0.0 (see `grade-full.json`).

## Diagnostic re-grade (candidate store.go only, candidate tests removed)

To separate the quality of the store implementation from the trial's own
flaky test, the grader was run again with only `store/store.go` replaced:
**PASS, score 100, no blocking code** (`grade-hidden-only.json`). All five
performance ratios stayed within their thresholds.

## Takeaway

* Official first-attempt result: **failed** (a candidate-authored test that
  races with its own writer). The hidden contract, cluster tests, checksums,
  formatting and protected-file checks all passed.
* The implementation itself is correct and fast; no difficulty increase was
  made on the strength of this run, because the recorded official result is a
  failure. The diagnostic pass is kept for transparency.
* Files: `prompt.md`, `instruction.md`, `store.diff`, `grade-full.json`,
  `grade-hidden-only.json`, `workspace/`.

## Re-run against the final hidden-test suite (20 hidden checks)

* After the hidden contract tests were extended to 20 checks in total (17
  contract + 3 cluster), the official grader was re-run on the trial candidate
  workspace (`grade.json`): **FAIL, blocking B1**, score 0. The visible test
  run passed this time (`go test ./...` exit 0), while the injected contract
  run panicked in the trial's own `TestTrialConcurrentUse` — the same race as
  the first run, so the trial's self-written concurrency test is flaky.
* `go test ./store/... -run TestTrialConcurrentUse -count=20` failed with
  `panic: entries hi out of bound` (readers call `s.Entries(1, 2, ...)` before
  the writer has appended entry 1 — the store is correct to panic, the test
  is not). A repeat run of the full hidden suite (17 contract + 3 cluster) on
  the trial store without its self-written test passed: 20/20 hidden tests,
  exit 0, 1.63 s + 1.47 s.
* Performance ratios on the re-run (`grade.json`): append_seq 0.00135,
  append_batch 0.005274, term_scan 0.004878, entries_read 0.0,
  compact_churn 0.0 — all within thresholds.
