#!/usr/bin/env bash
set -euo pipefail
parser="$(dirname "$0")/check-listeners.sh"
nb='ptcp:6641:0.0.0.0'
sb='ptcp:6642:0.0.0.0'
annotated='read-write role="" ptcp:6642:0.0.0.0'
bash "$parser" "$nb" "$sb"
bash "$parser" "$nb" "$annotated"
reject() {
  if bash "$parser" "$@" >/dev/null 2>&1; then
    echo "unexpected listener inventory accepted" >&2
    exit 1
  fi
}
reject "$nb"
reject "$nb" "$sb" extra
reject 'pssl:6641:0.0.0.0' "$sb"
reject "$nb" 'pssl:6642:0.0.0.0'
reject "$nb" 'read-write role="other" ptcp:6642:0.0.0.0'
reject "$nb" 'read-only role="" ptcp:6642:0.0.0.0'
reject "$nb" 'read-write role="" ptcp:6642:127.0.0.1'
reject "$nb" "$annotated"$'\n''pssl:6643:0.0.0.0'
reject "$nb"$'\n''ptcp:6643:0.0.0.0' "$sb"
reject "$nb" ''
echo "Listener inventory: 2 accepted and 10 rejected fixtures passed"
