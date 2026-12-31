#!/usr/bin/env bash
# Real three-replica NB RAFT cluster on loopback; fault injection on
# processes created by this harness only. No external database access.
set -euo pipefail
[[ "${OCTOGUARD_DISPOSABLE_VM:-}" == 1 && "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "$EUID" != 0 ]]
dir="$(mktemp -d)"
cleanup(){
 set +e
 for i in 1 2 3; do
  if [[ -f "$dir/pid$i" ]]; then kill "$(cat "$dir/pid$i")" 2>/dev/null; fi
 done
 rm -rf "$dir"
}
trap cleanup EXIT
schema=/usr/share/ovn/ovn-nb.ovsschema
[[ -r "$schema" ]]
start(){
 local i="$1"
 ovsdb-server "$dir/nb$i.db" --remote="punix:$dir/db$i.sock" --pidfile="$dir/pid$i" --unixctl="$dir/ctl$i" --detach --log-file="$dir/log$i"
}
stop(){
 local i="$1"
 kill -KILL "$(cat "$dir/pid$i")"
 rm -f "$dir/pid$i" "$dir/db$i.sock" "$dir/ctl$i"
 sleep 1
}
status(){ ovs-appctl -t "$dir/ctl$1" cluster/status OVN_Northbound; }
leader(){
 for i in 1 2 3; do
  if [[ -S "$dir/ctl$i" ]] && status "$i" 2>/dev/null | grep -q '^Role: leader'; then echo "$i"; return 0; fi
 done
 return 1
}
wait_leader(){
 for i in $(seq 1 40); do if leader; then return 0; fi; sleep 1; done
 for i in 1 2 3; do status "$i" >&2 || true; done
 return 1
}
ovsdb-tool create-cluster "$dir/nb1.db" "$schema" tcp:127.0.0.1:16651
start 1
wait_leader >/dev/null
for i in 2 3; do
 ovsdb-tool join-cluster "$dir/nb$i.db" OVN_Northbound "tcp:127.0.0.1:1665$i" tcp:127.0.0.1:16651
 start "$i"
done
for attempt in $(seq 1 40); do
 l="$(wait_leader)"
 s="$(status "$l")"
 if grep -q '127.0.0.1:16652' <<<"$s" && grep -q '127.0.0.1:16653' <<<"$s"; then break; fi
 sleep 1
done
l="$(wait_leader)"
status "$l" | tee ha-initial-status.txt
grep -q '127.0.0.1:16652' ha-initial-status.txt
grep -q '127.0.0.1:16653' ha-initial-status.txt
nb(){ ovn-nbctl --timeout=10 --db="unix:$dir/db$l.sock" "$@"; }
nb ls-add ha-switch
for p in ha-p1 ha-p2; do
 nb lsp-add ha-switch "$p"
 nb set Logical_Switch_Port "$p" options:ct-zone-limit=20 options:octoguard-ha=preserve
done
test_mode(){
 OCTOGUARD_HA_NB="unix:$dir/db$l.sock" OCTOGUARD_HA_MODE="$1" OCTOGUARD_HA_SNAPSHOT="$dir/snapshot.json" go test ./internal/nbguard -run '^TestRealClusterCAS$' -count=1 -v
}
test_mode initial | tee ha-initial.txt
dead="$l"
stop "$dead"
l="$(wait_leader)"
[[ "$l" != "$dead" ]]
status "$l" | tee ha-failover-status.txt
test_mode failover | tee ha-failover.txt
# With two of three members down, an attempted CAS must not acknowledge.
# The restored state may include the whole transaction or none, never a
# partial transaction. Treat an uncertain outcome as an error.
for i in 1 2 3; do
 if [[ "$i" != "$dead" && "$i" != "$l" ]]; then other="$i"; fi
done
stop "$other"
test_mode noquorum | tee ha-noquorum.txt
start "$dead"
start "$other"
l="$(wait_leader)"
status "$l" | tee ha-recovered-status.txt
test_mode recovered | tee ha-recovered.txt
echo 'REAL_OVSDB_NB_RAFT_CAS_FAILOVER_AND_QUORUM_LOSS=true' | tee ha-result.txt
