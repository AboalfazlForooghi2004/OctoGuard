#!/usr/bin/env bash
# Strict disposable DevStack listener inventory. No generic endpoint parsing.
set -euo pipefail
if [[ "$#" != 2 ]]; then
  echo "expected exactly two listener inventories (NB, SB)" >&2
  exit 1
fi
if [[ "$1" != 'ptcp:6641:0.0.0.0' ]]; then
  echo "unexpected NB listener inventory" >&2
  exit 1
fi
# OVN SB get-connection includes access mode and RBAC role on newer releases.
# Accept only the two exact observed representations of the same listener.
case "$2" in
  'ptcp:6642:0.0.0.0'|'read-write role="" ptcp:6642:0.0.0.0') ;;
  *) echo "unexpected SB listener inventory" >&2; exit 1 ;;
esac
