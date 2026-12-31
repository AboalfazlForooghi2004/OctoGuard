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
trap 'rm -f "$policy" "$policy.wrong"' EXIT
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
printf '%s\n' 'REAL_KEYSTONE_NEUTRON_NOVA_OVN_NATIVE_APPLY=true' | tee live-result.txt
