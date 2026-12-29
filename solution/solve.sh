#!/usr/bin/env bash
# Reference solution for the raftperf performance-optimization exercise.
# It replaces the candidate-editable store package with the optimized
# implementation shipped in solution/files/.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
WORKSPACE="${1:-$ROOT/environment/workspace}"

if [ ! -f "$WORKSPACE/store/store.go" ]; then
  echo "solve.sh: baseline store not found under $WORKSPACE/store" >&2
  exit 2
fi

cp "$ROOT/solution/files/store_optimized.go" "$WORKSPACE/store/store.go"

cd "$WORKSPACE"
gofmt -l store/store.go
go build ./...
go test ./store/... >/dev/null

echo "solve.sh: reference solution applied to $WORKSPACE/store/store.go"
