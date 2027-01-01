#!/usr/bin/env bash
# Real Keystone, Neutron, Nova and ML2/OVN; no simulated HTTP service.
set -euo pipefail
[[ "${OCTOGUARD_DISPOSABLE_VM:-}" == 1 && "${GITHUB_ACTIONS:-}" == true && "$EUID" != 0 ]]
bin="$(realpath "${1:?OctoGuard binary}")"
cd /opt/stack/devstack
set +u
source openrc admin admin
set -u
# Authenticated CLI calls use DevStack's actual service catalog.
openstack --version
sudo ovn-controller --version
sudo ovs-vswitchd --version
openstack compute service list -f json
openstack network agent list -f json
image="$(openstack image list --status active -f value -c ID | head -n1)"
[[ -n "$image" ]]
project="$(openstack token issue -f value -c project_id)"
[[ -n "$project" ]]
net="$(openstack network create octoguard-native -f value -c id)"
openstack subnet create --network "$net" --subnet-range 10.214.30.0/24 octoguard-native-subnet -f value -c id
p1="$(openstack port create --network "$net" octoguard-a -f value -c id)"
p2="$(openstack port create --network "$net" octoguard-b -f value -c id)"
openstack server create --wait --image "$image" --flavor m1.tiny --nic "port-id=$p1" octoguard-a -f value -c id
openstack server create --wait --image "$image" --flavor m1.tiny --nic "port-id=$p2" octoguard-b -f value -c id
# This independent test setup provisions baseline native limits. OctoGuard
# will read actual Neutron port ownership and then update native limits.
for p in "$p1" "$p2"; do
  openstack port show "$p" -f json > "$GITHUB_WORKSPACE/neutron-port-$p.json"
  sudo ovn-nbctl --timeout=10 set Logical_Switch_Port "$p" options:ct-zone-limit=20 options:octoguard-test=preserved
done
# DevStack's public catalog uses the host address. Only change the host to
# loopback, preserving the actual API path and port. No mock or proxy server.
catalog="$(openstack endpoint list --service network --interface public -f value -c URL)"
export OS_NETWORK_ENDPOINT="$(python3 - "$catalog" <<'PY2'
import sys, urllib.parse
u=urllib.parse.urlsplit(sys.argv[1].strip())
assert u.scheme=="http" and u.hostname and not u.username
assert not u.query and not u.fragment
path=u.path.rstrip("/")
if not path.endswith("/v2.0"): path+="/v2.0"
print(urllib.parse.urlunsplit(("http","127.0.0.1"+(":"+str(u.port) if u.port else ""),path,"","")))
PY2
)"
export OS_AUTH_TOKEN="$(openstack token issue -f value -c id)"
echo "::add-mask::$OS_AUTH_TOKEN"
cd "$GITHUB_WORKSPACE"
sudo install -d -m 0700 /var/lib/octoguard-lab
policy="$(mktemp)"
trap 'rm -f "$policy" "$policy.wrong" "$policy.next"' EXIT
printf '{"capacity":100,"reserve":20,"tenants":[{"project_id":"%s","ports":["%s","%s"],"budget":60}]}\n' "$project" "$p1" "$p2" > "$policy"
run() { sudo --preserve-env=OS_AUTH_TOKEN,OS_NETWORK_ENDPOINT "$bin" "$@"; }
for i in $(seq 1 60); do
  if run -mode ovn-plan -allow-ovn-lab-write -config "$policy" > live-plan.json 2>live-plan-error.log; then break; fi
  sleep 2
done
run -mode ovn-plan -allow-ovn-lab-write -config "$policy" | tee live-plan.json
# A valid real Keystone token cannot make a mismatched project policy valid.
sed "s/$project/00000000-0000-0000-0000-000000000000/" "$policy" > "$policy.wrong"
if run -mode ovn-plan -allow-ovn-lab-write -config "$policy.wrong"; then exit 1; fi
if sudo env OS_AUTH_TOKEN=invalid OS_NETWORK_ENDPOINT="$OS_NETWORK_ENDPOINT" "$bin" -mode ovn-plan -allow-ovn-lab-write -config "$policy"; then exit 1; fi
run -mode ovn-apply -allow-ovn-lab-write -config "$policy" | tee live-applied.json
for p in "$p1" "$p2"; do
  [[ "$(sudo ovn-nbctl get Logical_Switch_Port "$p" options:ct-zone-limit | tr -d '"')" == 30 ]]
  [[ "$(sudo ovn-nbctl get Logical_Switch_Port "$p" options:octoguard-test | tr -d '"')" == preserved ]]
done
sudo ovn-appctl -t ovn-controller ct-zone-list > live-zone-list.txt
sudo ovs-appctl dpctl/ct-get-limits system@ovs-system > live-zone-limits.txt
sudo python3 - <<'PY2'
import json
assert json.load(open("/var/lib/octoguard-lab/ovn-transaction.json"))["State"]=="committed"
PY2
# Real project-scoped token from an unrelated non-admin project.
foreign_token="$(cd /opt/stack/devstack; set +u; unset OS_AUTH_TOKEN OS_NETWORK_ENDPOINT; source openrc demo demo; openstack token issue -f value -c id)"
echo "::add-mask::$foreign_token"
if sudo env OS_AUTH_TOKEN="$foreign_token" OS_NETWORK_ENDPOINT="$OS_NETWORK_ENDPOINT" "$bin" -mode ovn-plan -allow-ovn-lab-write -config "$policy" > live-rbac.log 2>&1; then
  echo "unrelated real project token unexpectedly accepted" >&2; exit 1
fi
grep -E 'Neutron port lookup status (403|404)|not an eligible|ownership or placement mismatch' live-rbac.log
# Force actual Neutron regeneration of the LSP options; the native quota
# must persist without any OctoGuard reapply. A name edit changes revision.
for p in "$p1" "$p2"; do
  (unset OS_AUTH_TOKEN OS_NETWORK_ENDPOINT; openstack port set --name "octoguard-lifecycle-$p" "$p")
  [[ "$(sudo ovn-nbctl get Logical_Switch_Port "$p" options:ct-zone-limit | tr -d '"')" == 30 ]]
done
run -mode ovn-plan -allow-ovn-lab-write -config "$policy" > live-after-port-update.json
# Source-built OVN has its own DevStack service. While stopped no plan may
# claim local convergence; restart and verify the applied native limits.
sudo systemctl is-active --quiet devstack@ovn-controller.service
sudo systemctl stop devstack@ovn-controller.service
if run -mode ovn-plan -allow-ovn-lab-write -config "$policy" > live-controller-down.log 2>&1; then
  sudo systemctl start devstack@ovn-controller.service
  echo "plan accepted with OVN controller stopped" >&2; exit 1
fi
sudo systemctl start devstack@ovn-controller.service
# Capture actual post-restart convergence evidence without changing limits.
for i in $(seq 1 60); do
  if run -mode ovn-plan -allow-ovn-lab-write -config "$policy" > live-controller-restored.json 2>/dev/null; then break; fi
  sleep 2
done
if ! run -mode ovn-plan -allow-ovn-lab-write -config "$policy" > live-controller-restored.json; then
  sudo ovn-appctl -t ovn-controller ct-zone-list || true
  sudo ovs-appctl dpctl/ct-get-limits system@ovs-system || true
  for p in "$p1" "$p2"; do sudo ovn-nbctl get Logical_Switch_Port "$p" options || true; done
  sudo journalctl -u devstack@ovn-controller.service --no-pager -n 150 || true
  exit 1
fi
for p in "$p1" "$p2"; do [[ "$(sudo ovn-nbctl get Logical_Switch_Port "$p" options:ct-zone-limit | tr -d '"')" == 30 ]]; done
# Prove a restricted local principal can trigger only the root-enrolled fixed
# policy; the privileged helper itself is still a trusted lab-only NB writer.
[[ "${RUNNER_ENVIRONMENT:-}" == github-hosted ]]
sudo test ! -e /etc/octoguard
sudo useradd --system --no-create-home --shell /usr/sbin/nologin octoguard-writer
sudo install -d -m 0700 /etc/octoguard
sudo install -d -m 0755 /usr/libexec
sudo install -d -m 0700 /etc/octoguard/bin
sudo install -m 0700 "$bin" /etc/octoguard/octoguard
# Copy the exact source-built lab tools from the trusted runner before
# enrollment. The privileged child never searches the runner's PATH.
for tool in ovs-vsctl ovsdb-client ovs-appctl ovn-appctl ovs-ofctl ovn-nbctl ovn-sbctl ovs-dpctl; do
  sudo install -m 0700 "$(command -v "$tool")" "/etc/octoguard/bin/$tool"
done
sudo install -m 0755 "$GITHUB_WORKSPACE/deploy/writer/octoguard-apply-enrolled" /usr/libexec/octoguard-apply-enrolled
sudo install -m 0440 "$GITHUB_WORKSPACE/deploy/writer/octoguard-writer.sudoers" /etc/sudoers.d/octoguard-writer
sudo visudo -cf /etc/sudoers.d/octoguard-writer
for f in enrolled-policy.json neutron-token neutron-endpoint lab-only; do sudo install -m 0600 /dev/null "/etc/octoguard/$f"; done
sed 's/"budget":60/"budget":64/' "$policy" > "$policy.next"
sudo tee /etc/octoguard/enrolled-policy.json < "$policy.next" >/dev/null
printf "%s" "$OS_AUTH_TOKEN" | sudo tee /etc/octoguard/neutron-token >/dev/null
printf "%s" "$OS_NETWORK_ENDPOINT" | sudo tee /etc/octoguard/neutron-endpoint >/dev/null
echo "DISPOSABLE LAB ONLY" | sudo tee /etc/octoguard/lab-only >/dev/null
deny() { if "$@" >/dev/null 2>&1; then echo "unexpected writer privilege: $1" >&2; exit 1; fi; }
deny sudo -u octoguard-writer test -r /etc/octoguard/neutron-token
deny sudo -u octoguard-writer sudo -n /usr/libexec/octoguard-apply-enrolled --arbitrary
deny sudo -u octoguard-writer test -x /etc/octoguard/octoguard
deny sudo -u octoguard-writer sudo -n /etc/octoguard/octoguard -mode capabilities
deny sudo -u octoguard-writer sudo -n /bin/sh -c true
# Prove the local principal cannot connect to the actual NB socket directly.
ovsdb_client="$(command -v ovsdb-client)"
sudo "$ovsdb_client" list-dbs unix:/var/run/ovn/ovnnb_db.sock >/dev/null
if timeout 10 sudo -u octoguard-writer "$ovsdb_client" list-dbs unix:/var/run/ovn/ovnnb_db.sock > writer-boundary-nb.txt 2>&1; then
  echo "unrestricted NB socket remains reachable by unprivileged writer" >&2; exit 1
fi
grep -Ei "permission denied|operation not permitted" writer-boundary-nb.txt
# DevStack also exposes unauthenticated NB/SB TCP listeners. Unix denial
# alone is not containment. Inventory the exact disposable-lab configuration
# and fail closed if it changes (including any TLS or additional listener).
nb_connections="$(sudo ovn-nbctl get-connection)"
sb_connections="$(sudo ovn-sbctl get-connection)"
printf 'NB=%s\nSB=%s\n' "$nb_connections" "$sb_connections" | tee writer-boundary-listeners.txt
[[ "$nb_connections" == "ptcp:6641:0.0.0.0" ]]
[[ "$sb_connections" == "ptcp:6642:0.0.0.0" ]]
sudo "$ovsdb_client" list-dbs unix:/var/run/ovn/ovnsb_db.sock >/dev/null
if timeout 10 sudo -u octoguard-writer "$ovsdb_client" list-dbs unix:/var/run/ovn/ovnsb_db.sock > writer-boundary-sb.txt 2>&1; then
  echo "unrestricted SB socket remains reachable by unprivileged writer" >&2; exit 1
fi
grep -Ei "permission denied|operation not permitted" writer-boundary-sb.txt
# Read-only positive controls: confirm actual TCP access before containment.
# This is a disposable environment with no production credentials or data.
for port in 6641 6642; do
  timeout 10 sudo "$ovsdb_client" list-dbs "tcp:127.0.0.1:$port" >/dev/null
  timeout 10 sudo -u octoguard-writer "$ovsdb_client" list-dbs "tcp:127.0.0.1:$port" > "writer-boundary-before-$port.txt"
done
# The dedicated trigger account needs no IP network access. Reject all
# locally originated IPv4/IPv6 output for its UID, not other service UIDs.
# Keep the rules until this ephemeral VM is destroyed. The root helper
# uses the enrolled policy and remains subject to existing validation.
writer_uid="$(id -u octoguard-writer)"
[[ "$writer_uid" != 0 ]]
sudo iptables -I OUTPUT 1 -m owner --uid-owner "$writer_uid" -j REJECT
sudo ip6tables -I OUTPUT 1 -m owner --uid-owner "$writer_uid" -j REJECT
sudo iptables -C OUTPUT -m owner --uid-owner "$writer_uid" -j REJECT
sudo ip6tables -C OUTPUT -m owner --uid-owner "$writer_uid" -j REJECT
for port in 6641 6642; do
  if timeout 10 sudo -u octoguard-writer "$ovsdb_client" list-dbs "tcp:127.0.0.1:$port" > "writer-boundary-after-$port.txt" 2>&1; then
    echo "raw TCP OVSDB access remains reachable" >&2; exit 1
  fi
  timeout 10 sudo "$ovsdb_client" list-dbs "tcp:127.0.0.1:$port" >/dev/null
done
printf '%s\n' REAL_LAB_TCP_BYPASS_BEFORE_CONTAINMENT=true REAL_LAB_TCP_DENIED_AFTER_UID_FILTER=true REAL_LAB_ROOT_TCP_STILL_AVAILABLE=true | tee writer-boundary-network.txt
if ! sudo -u octoguard-writer sudo -n /usr/libexec/octoguard-apply-enrolled; then
  # Only static audit events are safe for this public CI artifact.
  sudo test ! -f /etc/octoguard/writer-audit.log || sudo cat /etc/octoguard/writer-audit.log | tee writer-boundary-audit.txt
  exit 1
fi
for p in "$p1" "$p2"; do [[ "$(sudo ovn-nbctl get Logical_Switch_Port "$p" options:ct-zone-limit | tr -d '"')" == 32 ]]; done
deny sudo -u octoguard-writer sudo -n /usr/libexec/octoguard-apply-enrolled
run -mode ovn-plan -allow-ovn-lab-write -config "$policy.next" > writer-boundary-plan.json
sudo cat /etc/octoguard/writer-audit.log > writer-boundary-audit.txt
sudo rm -f /etc/octoguard/neutron-token
printf "%s\n" REAL_FIXED_WRITER_ALLOWED=true REAL_RAW_NB_DENIED=true REAL_WRITER_RATE_LIMITED=true | tee writer-boundary-result.txt
printf '%s\n' 'REAL_KEYSTONE_NEUTRON_NOVA_OVN_NATIVE_APPLY=true' 'REAL_NEUTRON_CROSS_PROJECT_TOKEN_DENIED=true' 'REAL_OVN_CONTROLLER_RESTART_RECOVERED=true' | tee live-result.txt
