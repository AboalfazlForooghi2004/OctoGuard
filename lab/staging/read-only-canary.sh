#!/usr/bin/env bash
# Read-only staging sampling; must be run as the dedicated observer user.
set -euo pipefail
[[ "$EUID" != 0 && "$(id -un)" == octoguard-observer ]]
[[ "${OCTOGUARD_APPROVED_STAGING:-}" == 1 ]]
[[ $# == 1 ]]
samples="${OCTOGUARD_CANARY_SAMPLES:-60}"
interval="${OCTOGUARD_CANARY_INTERVAL:-60}"
[[ "$samples" =~ ^[0-9]+$ && "$interval" =~ ^[0-9]+$ ]]
(( samples >= 10 && samples <= 1440 && interval >= 5 && interval <= 300 ))
umask 077
out="$1"
mkdir -m 0700 -- "$out"
for ((i=1;i<=samples;i++)); do
  printf "%s\n" "$(date -u +%FT%TZ)" > "$out/sample-$i.timestamp"
  timeout 40 sudo -n /usr/local/libexec/octoguard-observe > "$out/sample-$i.json"
  python3 - "$out/sample-$i.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1]))
assert d["backend"] in ("standalone-ovs","ovs-read-only","ovn-read-only")
assert isinstance(d["observations"],(list,dict))
PY
  if (( i < samples )); then sleep "$interval"; fi
done
printf "read_only_samples=%s\ninterval_seconds=%s\n" "$samples" "$interval" > "$out/result.txt"
# Sample completion alone is not an approved enforcement canary.
