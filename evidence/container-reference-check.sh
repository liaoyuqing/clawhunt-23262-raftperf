#!/usr/bin/env bash
set -e
rm -rf /tmp/ws
cp -r /task/environment/workspace /tmp/ws
cp /task/solution/files/store_optimized.go /tmp/ws/store/store.go
cd /task
python3 tools/grade.py --workspace /tmp/ws --json /tmp/ref.json > /tmp/ref.out 2>&1 || true
python3 - <<'PY'
import json
d = json.load(open("/tmp/ref.json"))
print("VERDICT", d["verdict"], "BLOCKING", d["blocking"], "SCORE", d["score"])
print("RATIOS", json.dumps(d["ratios"], sort_keys=True))
PY
