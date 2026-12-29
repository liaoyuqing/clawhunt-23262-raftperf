#!/usr/bin/env bash
set -e
cd /task
python3 tools/grade.py --workspace "$1" --json /tmp/g.json > /tmp/g.out 2>&1 || true
python3 - <<'PY'
import json
d = json.load(open("/tmp/g.json"))
print("VERDICT", d["verdict"], "BLOCKING", d["blocking"], "SCORE", d["score"])
print("RACE", json.dumps(d["checks"].get("race")))
print("RATIOS", json.dumps(d["ratios"], sort_keys=True))
PY
