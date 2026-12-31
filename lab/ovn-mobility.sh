#!/usr/bin/env bash
# Real OVN two chassis, separate network namespaces and kernel datapaths.
# Invoked by ovn-write.sh on a disposable VM; its Neutron API is a fixture.
set -euo pipefail
[[ "${OCTOGUARD_DISPOSABLE_VM:-}" == 1 && "$EUID" == 0 ]]
bin="${1:?binary}" policy="${2:?policy}" p1="${3:?port}" p2="${4:?port}"
ns=og-chassis-b
dir="$(mktemp -d /run/og-chassis-b.XXXXXX)"
cleanup() {
  set +e
  for f in controller.pid vswitchd.pid ovsdb.pid; do
    if [[ -f "$dir/$f" ]]; then kill "$(cat "$dir/$f")" 2>/dev/null; fi
  done
  ip netns del "$ns" 2>/dev/null
  ip link del og-underlay-a 2>/dev/null
  rm -rf "$dir"
}
trap cleanup EXIT
ip netns add "$ns"
ip link add og-underlay-a type veth peer name og-underlay-b
ip link set og-underlay-b netns "$ns"
ip addr add 10.77.240.1/30 dev og-underlay-a
ip link set og-underlay-a up
ip -n "$ns" addr add 10.77.240.2/30 dev og-underlay-b
ip -n "$ns" link set og-underlay-b up
ip -n "$ns" link set lo up
ovs-vsctl set Open_vSwitch . external_ids:ovn-encap-ip=10.77.240.1
ovsdb-tool create "$dir/conf.db" /usr/share/openvswitch/vswitch.ovsschema
nsexec() { ip netns exec "$ns" env OVS_RUNDIR="$dir" OVN_RUNDIR="$dir" "$@"; }
nsexec ovsdb-server "$dir/conf.db" --remote="punix:$dir/db.sock" --pidfile="$dir/ovsdb.pid" --unixctl="$dir/ovsdb.ctl" --detach --log-file="$dir/ovsdb.log"
bvs() { nsexec ovs-vsctl --db="unix:$dir/db.sock" --timeout=10 "$@"; }
bvs --no-wait init
bvs --no-wait set Open_vSwitch . external_ids:system-id=octoguard-ci-b external_ids:hostname=octoguard-ci-b external_ids:ovn-remote=unix:/var/run/ovn/ovnsb_db.sock external_ids:ovn-encap-type=geneve external_ids:ovn-encap-ip=10.77.240.2
nsexec ovs-vswitchd "unix:$dir/db.sock" --pidfile="$dir/vswitchd.pid" --unixctl="$dir/vswitchd.ctl" --detach --log-file="$dir/vswitchd.log"
nsexec ovn-controller "unix:$dir/db.sock" --pidfile="$dir/controller.pid" --unixctl="$dir/controller.ctl" --detach --log-file="$dir/controller.log"
wait_for() {
  for i in $(seq 1 60); do if "$@"; then return 0; fi; sleep 1; done
  echo "Timed out: $*" >&2
  tail -30 "$dir/controller.log" >&2 || true
  return 1
}
second_ready() { bvs br-exists br-int && [[ -n "$(ovn-sbctl --bare --columns=_uuid find Chassis name=octoguard-ci-b)" ]]; }
wait_for second_ready
second="$(ovn-sbctl --bare --columns=_uuid find Chassis name=octoguard-ci-b)"
first="$(ovn-sbctl --bare --columns=_uuid find Chassis name=octoguard-ci)"
[[ -n "$first" && -n "$second" && "$first" != "$second" ]]
# Migration overlap: both controllers have the same logical port, requested
# by the real NB CMS option. Refuse the ambiguous placement.
ovn-nbctl set Logical_Switch_Port "$p1" options:requested-chassis=octoguard-ci,octoguard-ci-b
bvs add-port br-int og-b1 -- set Interface og-b1 type=internal external_ids:iface-id="$p1"
overlap() { ovn-sbctl get Port_Binding "$p1" additional_chassis | grep -q "$second"; }
wait_for overlap
if "$bin" -mode ovn-plan -allow-ovn-lab-write -config "$policy" > mobility-overlap.log 2>&1; then echo "unsafe overlap accepted"; exit 1; fi
grep -E 'not exclusively up|foreign requested chassis|NB requested chassis|multiple requested chassis' mobility-overlap.log
# Move the binding entirely to chassis B. The native limit must follow the
# port; the original host must not write it using a stale Neutron observation.
ovs-vsctl --if-exists del-port br-int og-p1
ovn-nbctl set Logical_Switch_Port "$p1" options:requested-chassis=octoguard-ci-b
on_b() { ovn-sbctl get Port_Binding "$p1" chassis | grep -q "$second"; }
wait_for on_b
bzone() { nsexec ovn-appctl -t "$dir/controller.ctl" ct-zone-list | awk -v p="$p1" '$1==p{print $2}'; }
b_limit() { local z; z="$(bzone)"; [[ -n "$z" ]] && nsexec ovs-appctl -t "$dir/vswitchd.ctl" dpctl/ct-get-limits system@ovs-system "zone=$z" | grep -q "zone=$z,limit=30,"; }
wait_for b_limit
if "$bin" -mode ovn-plan -allow-ovn-lab-write -config "$policy" > mobility-remote.log 2>&1; then echo "remote binding accepted"; exit 1; fi
grep -E 'not exclusively up|foreign requested chassis|native NB/local convergence' mobility-remote.log
# Return to the original chassis; the fixture remains stable on chassis A.
bvs --if-exists del-port br-int og-b1
ovn-nbctl set Logical_Switch_Port "$p1" options:requested-chassis=octoguard-ci
ovs-vsctl --may-exist add-port br-int og-p1 -- set Interface og-p1 type=internal external_ids:iface-id="$p1"
plan_ok() { "$bin" -mode ovn-plan -allow-ovn-lab-write -config "$policy" > mobility-return.json 2>mobility-return.log; }
wait_for plan_ok
# Controller failure/restart: the native writer must fail closed while
# local accounting is unavailable, then resume only after convergence.
systemctl stop ovn-host
if "$bin" -mode ovn-plan -allow-ovn-lab-write -config "$policy" > mobility-stopped.log 2>&1; then echo "stopped controller accepted"; exit 1; fi
systemctl start ovn-host
wait_for plan_ok
for p in "$p1" "$p2"; do [[ "$(ovn-nbctl get Logical_Switch_Port "$p" options:ct-zone-limit | tr -d '"')" == 30 ]]; done
printf '%s\n' '{"real_ovn_chassis":2,"separate_netns":true,"overlap_denied":true,"remote_binding_denied":true,"native_limit_followed":true,"controller_restart_recovered":true,"neutron":"API contract fixture","nova_live_migration":false}' | tee mobility-result.json
