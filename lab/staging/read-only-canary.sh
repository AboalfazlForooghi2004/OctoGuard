#!/usr/bin/env bash
# Read-only staging sampling; must be run as the dedicated observer user.
set -euo pipefail
[[ "$EUID" != 0 && "$(id -un)" == octoguard-observer ]]
[[ "${OCTOGUARD_APPROVED_STAGING:-}" == 1 ]]
[[ $# == 1 ]]
samples="${OCTOGUARD_CANARY_SAMPLES:-1441}"
interval="${OCTOGUARD_CANARY_INTERVAL:-60}"
[[ "$samples" =~ ^[1-9][0-9]{0,3}$ && "$interval" =~ ^[1-9][0-9]{0,2}$ ]]
(( samples >= 10 && samples <= 1441 && interval >= 5 && interval <= 300 ))
umask 077
verifier="$(dirname -- "$0")/verify-canary.py"
out="$1"
mkdir -m 0700 -- "$out"
for ((i=1;i<=samples;i++)); do
  printf "%s\n" "$(date -u +%FT%TZ)" > "$out/sample-$i.timestamp"
  timeout 40 sudo -n /usr/local/libexec/octoguard-observe > "$out/sample-$i.json"
  python3 -I "$verifier" --sample "$out/sample-$i.json"
  if (( i < samples )); then sleep "$interval"; fi
done
printf "read_only_samples=%s\ninterval_seconds=%s\n" "$samples" "$interval" > "$out/result.txt"
# Sample completion alone is not an approved enforcement canary.
