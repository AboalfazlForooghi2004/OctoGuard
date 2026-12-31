#!/usr/bin/env bash
# Two actually registered Nova compute nodes; test native quota follows Nova
# migration, and old chassis refuses stale policy. No synthetic binding.
set -euo pipefail
[[ "${OCTOGUARD_DISPOSABLE_VM:-}" == 1 && "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted ]]
bin="$(realpath "${1:?binary}")"
cd /opt/stack/devstack
set +u
source openrc admin admin
set -u
dest=og-compute-b
source_host="$(openstack compute service list --service nova-compute -f value -c Host | grep -Fxv "$dest" | head -n1)"
[[ -n "$source_host" ]]
image="$(openstack image list --status active -f value -c ID | head -n1)"
project="$(openstack token issue -f value -c project_id)"
net="$(openstack network create octoguard-migration -f value -c id)"
openstack subnet create --network "$net" --subnet-range 10.214.31.0/24 octoguard-migration-subnet -f value -c id
port="$(openstack port create --network "$net" octoguard-migration -f value -c id)"
server="$(openstack --os-compute-api-version 2.74 server create --wait --host "$source_host" --image "$image" --flavor m1.tiny --nic "port-id=$port" octoguard-migration -f value -c id)"
[[ "$(openstack server show "$server" -f value -c OS-EXT-SRV-ATTR:host)" == "$source_host" ]]
sudo ovn-nbctl set Logical_Switch_Port "$port" options:ct-zone-limit=20
catalog="$(openstack endpoint list --service network --interface public -f value -c URL)"
export OS_NETWORK_ENDPOINT="$(python3 - "$catalog" <<'PY2'
import sys, urllib.parse
u=urllib.parse.urlsplit(sys.argv[1].strip())
assert u.scheme=="http" and u.hostname and not u.username
p=u.path.rstrip("/")
if not p.endswith("/v2.0"): p+="/v2.0"
print(urllib.parse.urlunsplit(("http","127.0.0.1"+(":"+str(u.port) if u.port else ""),p,"","")))
PY2
)"
OCTOGUARD_NEUTRON_TOKEN="$(openstack token issue -f value -c id)"
echo "::add-mask::$OCTOGUARD_NEUTRON_TOKEN"
cd "$GITHUB_WORKSPACE"
sudo install -d -m 0700 /var/lib/octoguard-lab
policy="$(mktemp)"
trap 'rm -f "$policy"' EXIT
printf '{"capacity":100,"reserve":20,"tenants":[{"project_id":"%s","ports":["%s"],"budget":30}]}\n' "$project" "$port" > "$policy"
run() { OS_AUTH_TOKEN="$OCTOGUARD_NEUTRON_TOKEN" sudo --preserve-env=OS_AUTH_TOKEN,OS_NETWORK_ENDPOINT "$bin" "$@"; }
for i in $(seq 1 60); do
  if run -mode ovn-plan -allow-ovn-lab-write -config "$policy" > migration-before.json 2>/dev/null; then break; fi
  sleep 2
done
run -mode ovn-apply -allow-ovn-lab-write -config "$policy" | tee migration-applied.json
# A live block migration of an actual Nova instance, not a port mutation.
# CLI --wait alone is not evidence of migration success.
migration_evidence() {
  openstack server show "$server" -f json > migration-server.json || true
  openstack server migration list --server "$server" -f json > migration-records.json || true
  openstack server event list "$server" -f json > migration-events.json || true
  cat migration-records.json migration-events.json
  sudo journalctl -u devstack@n-cpu.service --no-pager --since '5 minutes ago' | grep -Ei 'migration|error|exception|libvirt' | tail -n 70 || true
  ssh -i "$HOME/.ssh/og-compute-b" -o IdentitiesOnly=yes -o StrictHostKeyChecking=yes -o "UserKnownHostsFile=$HOME/.ssh/og-compute-b-known-hosts" stack@192.168.244.2 "sudo journalctl -u devstack@n-cpu.service --no-pager --since '5 minutes ago' | grep -Ei 'migration|error|exception|libvirt' | tail -n 70" || true
}
if ! openstack server migrate --live-migration --host "$dest" --block-migration --wait "$server"; then
  migration_evidence; exit 1
fi
if [[ "$(openstack server show "$server" -f value -c OS-EXT-SRV-ATTR:host)" != "$dest" || "$(openstack server show "$server" -f value -c status)" != ACTIVE ]]; then
  migration_evidence; exit 1
fi
openstack server migration list --server "$server" -f json > migration-records.json
openstack server show "$server" -f json > migration-server.json
openstack port show "$port" -f json > migration-neutron-port.json
# The stale source port policy must now fail closed; the native limit remains.
if run -mode ovn-plan -allow-ovn-lab-write -config "$policy" > migration-stale-source.log 2>&1; then exit 1; fi
[[ "$(sudo ovn-nbctl get Logical_Switch_Port "$port" options:ct-zone-limit | tr -d '"')" == 30 ]]
remote() { ssh -i "$HOME/.ssh/og-compute-b" -o IdentitiesOnly=yes -o StrictHostKeyChecking=yes -o "UserKnownHostsFile=$HOME/.ssh/og-compute-b-known-hosts" stack@192.168.244.2 "$@"; }
for i in $(seq 1 60); do
  zone="$(remote 'sudo ovn-appctl -t ovn-controller ct-zone-list' | awk -v p="$port" '$1==p{print $2}')"
  if [[ -n "$zone" ]] && remote "sudo ovs-appctl dpctl/ct-get-limits system@ovs-system zone=$zone" | grep -q "zone=$zone,limit=30,"; then break; fi
  sleep 2
done
[[ -n "$zone" ]]
remote "sudo ovs-appctl dpctl/ct-get-limits system@ovs-system zone=$zone" | tee migration-destination-limit.txt
grep -q "zone=$zone,limit=30," migration-destination-limit.txt
printf '%s\n' 'REAL_NOVA_LIVE_MIGRATION_NATIVE_LIMIT_FOLLOWS=true' | tee migration-result.txt
