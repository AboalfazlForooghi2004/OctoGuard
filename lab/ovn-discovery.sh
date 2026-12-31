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
