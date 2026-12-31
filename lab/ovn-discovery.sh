#!/bin/bash
# Disposable VM only; starts OVN on the local OVS daemon.
set -euo pipefail
[[ "${OCTOGUARD_DISPOSABLE_VM:-}" == 1 && "$EUID" == 0 ]]
bin="$(realpath "${1:?compiled OctoGuard binary required}")"
ovs-vsctl set Open_vSwitch . external_ids:system-id=octoguard-ci \
    external_ids:ovn-remote=unix:/var/run/ovn/ovnsb_db.sock \
    external_ids:ovn-encap-type=geneve external_ids:ovn-encap-ip=127.0.0.1
systemctl start ovn-central
systemctl restart ovn-host
ovn-nbctl --timeout=10 ls-add og-switch
ovn-nbctl --timeout=10 lsp-add og-switch og-lsp
ovn-nbctl --timeout=10 lsp-set-addresses og-lsp "02:00:00:00:00:01 10.78.0.1"
# ovn-controller creates br-int asynchronously.
for i in $(seq 1 30); do
  if ovs-vsctl br-exists br-int; then break; fi
  sleep 1
done
ovs-vsctl --timeout=10 add-port br-int og-port -- set Interface og-port type=internal external_ids:iface-id=og-lsp
for i in $(seq 1 45); do
  if ovn-appctl -t ovn-controller ct-zone-list | grep -q '^og-lsp '; then break; fi
  sleep 1
done
ovn-appctl -t ovn-controller ct-zone-list
before="$(ovs-appctl dpctl/ct-get-limits system@ovs-system)"
"$bin" -mode capabilities | tee ovn-capabilities.json
"$bin" -mode auto-inspect | tee ovn-auto.json
python3 - <<'PY2'
import json
c=json.load(open("ovn-capabilities.json"))
assert c["read_backend"]=="ovn-read-only" and c["lab_write"]["state"]!="eligible",c
a=json.load(open("ovn-auto.json"))
assert a["backend"]=="ovn-read-only" and any(r["owner"]=="og-lsp" for r in a["observations"]),a
PY2
"$bin" -mode ovn-inspect | tee ovn-discovery.json
python3 - <<'PY'
import json
rows=json.load(open("ovn-discovery.json"))
assert any(r["owner"]=="og-lsp" and r["zone"]>0 for r in rows),rows
PY
after="$(ovs-appctl dpctl/ct-get-limits system@ovs-system)"
[[ "$before" == "$after" ]]
if "$bin" -mode preflight; then
  echo "standalone preflight accepted OVN ownership" >&2
  exit 1
fi
echo "OVN read-only discovery and ownership guard verified"

# This explicit mutation is performed by the isolated test harness, NOT by
# OctoGuard. Observe whether the native NB option converges to the local zone.
# Older OVN accepts arbitrary options maps without implementing their meaning.
ovn-nbctl --timeout=10 set Logical_Switch_Port og-lsp options:ct-zone-limit=123
zone="$(ovn-appctl -t ovn-controller ct-zone-list | awk '$1=="og-lsp"{print $2}')"
observed=false
for i in $(seq 1 15); do
  if ovs-appctl dpctl/ct-get-limits system@ovs-system "zone=$zone" | grep -q "zone=$zone,limit=123,"; then
    observed=true
    break
  fi
  sleep 1
done
echo "NATIVE_NB_LIMIT_CONVERGED=$observed"
"$bin" -mode capabilities -ovn-native-port og-lsp | tee ovn-native-capabilities.json
python3 - "$observed" <<'PY2'
import json,sys
r=json.load(open("ovn-native-capabilities.json"))
assert r["ovn_native_limit"]["state"] == ("observed-converged" if sys.argv[1]=="true" else "unknown"),r
assert r["lab_write"]["state"]!="eligible",r
PY2
if [[ "${OCTOGUARD_EXPECT_NATIVE_NB:-}" == 1 && "$observed" != true ]]; then
  echo "Expected native NB limit did not converge" >&2
  exit 1
fi
if [[ "$observed" == true ]]; then
  "$bin" -mode auto-inspect | tee ovn-native-observation.json
  python3 - <<'PY2'
import json
a=json.load(open("ovn-native-observation.json"))
assert a["backend"]=="ovn-read-only"
assert any(r["owner"]=="og-lsp" and r["limit"]==123 and r["explicit"] for r in a["observations"]),a
PY2
fi
ovn-nbctl --timeout=10 remove Logical_Switch_Port og-lsp options ct-zone-limit
