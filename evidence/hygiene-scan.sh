#!/usr/bin/env bash
# Verify that the shipped task tree contains no secret, no local path and no
# placeholder text, and that the upstream licence is intact.
# The scan excludes this file and the vendor directory.
cd /task

fail=0

scan() {
  local name="$1"
  local pattern="$2"
  shift 2
  local hits
  hits="$(grep -rInE "$pattern" --exclude-dir=vendor --exclude-dir=raftlib --exclude-dir=trials --exclude=hygiene-scan.sh "$@" . || true)"
  if [ -z "$hits" ]; then
    echo "SCAN_OK $name"
  else
    echo "SCAN_HIT $name"
    echo "$hits" | head -10
    fail=1
  fi
}

scan "secret-prefix" "cph_[A-Za-z0-9]{8,}" .
scan "github-token" "gh[pou]_[A-Za-z0-9]{20,}" .
scan "auth-header" "Authoriz[a]tion:[[:space:]]*Bearer" .
scan "loopback" "\b(localhost|127\.0\.0\.1|0\.0\.0\.0)\b" .
scan "windows-path" "[[:space:]\"\x27(][A-Za-z]:\\\\" .
scan "placeholder-word" "TODO|placeholder|lorem ipsum" .

if [ -s /task/environment/workspace/raftlib/LICENSE ]; then echo "SCAN_OK raftlib-licence"; else echo "SCAN_HIT raftlib-licence"; fail=1; fi
if [ -s /task/environment/workspace/raftlib/UPSTREAM-PROVENANCE.json ]; then echo "SCAN_OK upstream-provenance"; else echo "SCAN_HIT upstream-provenance"; fail=1; fi

if [ "$fail" = "0" ]; then
  echo "HYGIENE_RESULT all_ok=True"
else
  echo "HYGIENE_RESULT all_ok=False"
fi
exit $fail
