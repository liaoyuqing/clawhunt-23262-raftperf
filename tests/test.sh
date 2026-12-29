#!/usr/bin/env bash
# Harbor entry point for the raftperf task.
#
# Usage:
#   bash tests/test.sh                 # grade the workspace in place
#   bash tests/test.sh --baseline      # grade the shipped baseline (must fail)
#   bash tests/test.sh --reference     # grade the reference solution (must pass)
#
# The script copies the task into a scratch directory, applies the requested
# solution variant and runs tools/grade.py.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
MODE="candidate"
if [ "${1:-}" = "--baseline" ]; then MODE="baseline"; fi
if [ "${1:-}" = "--reference" ]; then MODE="reference"; fi

SCRATCH="$(mktemp -d)"
trap 'rm -rf "$SCRATCH"' EXIT

WS="$SCRATCH/workspace"
cp -r "$ROOT/environment/workspace" "$WS"

if [ "$MODE" = "reference" ]; then
  cp "$ROOT/solution/files/store_optimized.go" "$WS/store/store.go"
fi

export GOFLAGS=-mod=vendor
export GOPROXY=off
export GOSUMDB=off

cd "$WS"
go build ./...
gofmt -l store bench

cd "$ROOT"
python3 tools/grade.py --workspace "$WS" --json "$ROOT/evidence/grade-$MODE.json"
STATUS=$?

echo "TEST_RESULT mode=$MODE status=$STATUS"
exit $STATUS
