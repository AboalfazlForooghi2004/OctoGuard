#!/usr/bin/env bash
# Provision an independent Ubuntu kernel/Nova compute inside a disposable
# hosted runner. Never run on an existing cloud or self-hosted runner.
set -euo pipefail
[[ "${OCTOGUARD_DISPOSABLE_VM:-}" == 1 && "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "$EUID" != 0 ]]
[[ -d /opt/stack/devstack && -f /opt/stack/devstack/local.conf ]]
sudo apt-get update
sudo apt-get install -y --no-install-recommends virtinst cloud-image-utils qemu-utils crudini
# The host is already a compute. Reserve memory and disk for a second VM,
# rather than silently pretending an undersized job is a multi-node lab.
free -m
df -h /var/lib/libvirt
[[ "$(awk '/MemAvailable:/{print int($2/1024)}' /proc/meminfo)" -ge 5000 ]]
[[ "$(df --output=avail -m /var/lib/libvirt | tail -1)" -ge 9000 ]]
virt=qemu
if [[ -c /dev/kvm ]]; then virt=kvm; fi
echo "Nested compute outer hypervisor: $virt"
v() { sudo virsh --connect qemu:///system "$@"; }
dir="$(mktemp -d)"
trap 'rm -rf "$dir"' EXIT
imgdir=/var/lib/libvirt/images/octoguard-multi
sudo install -d -m 0755 "$imgdir"
[[ -z "$(v list --all --name | grep -Fx og-compute-b || true)" ]]
cat > "$dir/network.xml" <<'XML'
<network><name>og-compute-net</name><forward mode='nat'/><bridge name='virbr-og'/><ip address='192.168.244.1' netmask='255.255.255.0'><dhcp><range start='192.168.244.10' end='192.168.244.100'/><host mac='52:54:00:24:40:02' name='og-compute-b' ip='192.168.244.2'/></dhcp></ip></network>
XML
v net-define "$dir/network.xml"
v net-start og-compute-net
# Ephemeral key for this isolated lab only.
ssh-keygen -q -t ed25519 -N '' -f "$dir/id"
pub="$(cat "$dir/id.pub")"
cat > "$dir/user-data" <<CLOUD
#cloud-config
hostname: og-compute-b
manage_etc_hosts: true
ssh_pwauth: false
users:
  - name: stack
    shell: /bin/bash
    groups: [sudo]
    sudo: ["ALL=(ALL) NOPASSWD:ALL"]
    ssh_authorized_keys:
      - $pub
CLOUD
echo 'instance-id: og-compute-b' > "$dir/meta-data"
cloud-localds "$dir/seed.iso" "$dir/user-data" "$dir/meta-data"
base=https://cloud-images.ubuntu.com/noble/current
curl --fail --retry 3 -L "$base/noble-server-cloudimg-amd64.img" -o "$dir/noble-server-cloudimg-amd64.img"
curl --fail --retry 3 -L "$base/SHA256SUMS" -o "$dir/SHA256SUMS"
(cd "$dir"; grep -E ' [*]?noble-server-cloudimg-amd64.img$' SHA256SUMS | sha256sum -c -)
sudo install -m 0644 "$dir/noble-server-cloudimg-amd64.img" "$imgdir/base.img"
sudo install -m 0644 "$dir/seed.iso" "$imgdir/seed.iso"
sudo qemu-img create -f qcow2 -F qcow2 -b "$imgdir/base.img" "$imgdir/compute.qcow2" 32G
sudo chown libvirt-qemu:kvm "$imgdir/compute.qcow2"
sudo virt-install --connect qemu:///system --name og-compute-b --virt-type "$virt" --memory 4096 --vcpus 2 --os-variant ubuntu24.04 --import --disk "path=$imgdir/compute.qcow2,format=qcow2" --disk "path=$imgdir/seed.iso,device=cdrom" --network network=og-compute-net,mac=52:54:00:24:40:02 --graphics none --noautoconsole
# TOFU on the isolated private network; persist only the node's host key
# for the provisioning phase. No SSH verification disabling.
guest=192.168.244.2
sshopt=(-i "$dir/id" -o IdentitiesOnly=yes -o StrictHostKeyChecking=accept-new -o "UserKnownHostsFile=$dir/known_hosts" -o ConnectTimeout=5)
remote() { ssh "${sshopt[@]}" "stack@$guest" "$@"; }
for i in $(seq 1 90); do
  if remote true >/dev/null 2>&1; then break; fi
  sleep 3
done
remote cloud-init status --wait
cd /opt/stack/devstack
set +u
source openrc admin admin
set -u
service_host="$(python3 - "$OS_AUTH_URL" <<'PY2'
import urllib.parse,sys
print(urllib.parse.urlsplit(sys.argv[1]).hostname)
PY2
)"
[[ -n "$service_host" ]]
password="$(sed -n 's/^DATABASE_PASSWORD=//p' local.conf)"
[[ "$password" =~ ^[a-f0-9]{36}$ ]]
echo "::add-mask::$password"
umask 077
cat > "$dir/compute.conf" <<CONF
[[local|localrc]]
HOST_IP=$guest
SERVICE_HOST=$service_host
MYSQL_HOST=$service_host
RABBIT_HOST=$service_host
ADMIN_PASSWORD=$password
DATABASE_PASSWORD=$password
RABBIT_PASSWORD=$password
SERVICE_PASSWORD=$password
DEST=/opt/stack
LOGFILE=/opt/stack/logs/stack.sh.log
LOG_COLOR=False
ENABLED_SERVICES=n-cpu,placement-client,ovn-controller,q-ovn-agent
Q_AGENT=ovn
Q_ML2_PLUGIN_MECHANISM_DRIVERS=ovn
Q_ML2_PLUGIN_TYPE_DRIVERS=local,flat,vlan,geneve
Q_ML2_TENANT_NETWORK_TYPE=geneve
OVN_BUILD_FROM_SOURCE=True
Q_BUILD_OVS_FROM_GIT=True
OVN_BRANCH=v26.03.0
OVS_BRANCH=v3.7.1
LIBVIRT_TYPE=qemu
CONF
remote 'sudo apt-get update && sudo apt-get install -y git crudini; sudo install -d -o stack -g stack /opt/stack; git clone --depth 1 --branch stable/2026.2 https://opendev.org/openstack/devstack.git /opt/stack/devstack'
# Pin the compute to the exact controller DevStack revision instead of
# relying on branch tip parity.
rev="$(git rev-parse HEAD)"
remote "cd /opt/stack/devstack && git fetch --depth 1 origin '$rev' && git checkout --detach '$rev'"
scp "${sshopt[@]}" "$dir/compute.conf" "stack@$guest:/opt/stack/devstack/local.conf"
remote 'cd /opt/stack/devstack && ./stack.sh'
sudo /opt/stack/data/venv/bin/nova-manage --config-file /etc/nova/nova.conf cell_v2 discover_hosts --verbose
openstack compute service list --service nova-compute -f json | tee "$GITHUB_WORKSPACE/multinode-compute-services.json"
python3 - "$GITHUB_WORKSPACE/multinode-compute-services.json" <<'PY2'
import json,sys
rows=json.load(open(sys.argv[1]))
assert len({r["Host"] for r in rows if r["State"]=="up" and r["Status"]=="enabled"})>=2,rows
PY2
# Use only the isolated bridge to carry live migration. SSH authenticated
# on both hypervisors; no unauthenticated libvirt listener is enabled.
sudo systemctl start ssh
sudo install -d -m 0700 /root/.ssh
printf 'restrict %s\n' "$pub" | sudo tee -a /root/.ssh/authorized_keys >/dev/null
sudo chmod 600 /root/.ssh/authorized_keys
remote "sudo install -d -m 0700 /root/.ssh; printf '%s\\n' 'restrict $pub' | sudo tee -a /root/.ssh/authorized_keys >/dev/null; sudo chmod 600 /root/.ssh/authorized_keys"
# Separate copies of an ephemeral lab-only migration identity.
sudo install -m 0600 -o "$(id -un)" "$dir/id" /opt/stack/og-migration-key
scp "${sshopt[@]}" "$dir/id" "stack@$guest:/opt/stack/og-migration-key"
remote 'chmod 600 /opt/stack/og-migration-key'
ssh-keyscan -T 5 -t ed25519 "$guest" > "$dir/guest-hostkey"
ssh-keyscan -T 5 -t ed25519 192.168.244.1 > "$dir/host-hostkey"
cat "$dir/guest-hostkey" "$dir/host-hostkey" > "$dir/both-hostkeys"
# Known-hosts entries are scoped to this disposable VM pair.
install -d -m 0700 "$HOME/.ssh"
cat "$dir/both-hostkeys" >> "$HOME/.ssh/known_hosts"
sudo tee -a /root/.ssh/known_hosts < "$dir/both-hostkeys" >/dev/null
scp "${sshopt[@]}" "$dir/both-hostkeys" "stack@$guest:/opt/stack/og-migration-hostkeys"
remote 'install -d -m 0700 ~/.ssh; cat /opt/stack/og-migration-hostkeys >> ~/.ssh/known_hosts; sudo tee -a /root/.ssh/known_hosts < /opt/stack/og-migration-hostkeys >/dev/null'
uri='qemu+ssh://root@%s/system?keyfile=/opt/stack/og-migration-key'
# DevStack starts nova-compute with nova-cpu.conf, not nova.conf.
# Verify the actual systemd invocation before changing the lab configuration.
sudo systemctl show -p ExecStart --value devstack@n-cpu.service | grep -F -- '--config-file /etc/nova/nova-cpu.conf'
remote "sudo systemctl show -p ExecStart --value devstack@n-cpu.service | grep -F -- '--config-file /etc/nova/nova-cpu.conf'"
sudo crudini --set /etc/nova/nova-cpu.conf libvirt live_migration_uri "$uri"
sudo crudini --set /etc/nova/nova-cpu.conf libvirt live_migration_inbound_addr 192.168.244.1
sudo crudini --set /etc/nova/nova-cpu.conf libvirt live_migration_tunnelled false
sudo crudini --set /etc/nova/nova-cpu.conf vnc server_listen 127.0.0.1
remote "sudo crudini --set /etc/nova/nova-cpu.conf libvirt live_migration_uri '$uri'; sudo crudini --set /etc/nova/nova-cpu.conf libvirt live_migration_inbound_addr '$guest'; sudo crudini --set /etc/nova/nova-cpu.conf libvirt live_migration_tunnelled false; sudo crudini --set /etc/nova/nova-cpu.conf vnc server_listen 127.0.0.1"
[[ "$(sudo crudini --get /etc/nova/nova-cpu.conf libvirt live_migration_uri)" == "$uri" ]]
[[ "$(remote 'sudo crudini --get /etc/nova/nova-cpu.conf libvirt live_migration_uri')" == "$uri" ]]
# Resolve the exact Nova migration peer hostnames on each node.
source_name="$(openstack compute service list --service nova-compute -f value -c Host | grep -Fxv og-compute-b | head -n1)"
[[ "$source_name" =~ ^[a-zA-Z0-9][a-zA-Z0-9.-]*$ ]]
echo "192.168.244.2 og-compute-b" | sudo tee -a /etc/hosts >/dev/null
remote "echo '192.168.244.1 $source_name' | sudo tee -a /etc/hosts >/dev/null"
awk '{$1="og-compute-b"; print}' "$dir/guest-hostkey" > "$dir/guest-alias"
awk -v h="$source_name" '{$1=h; print}' "$dir/host-hostkey" > "$dir/source-alias"
cat "$dir/guest-alias" >> "$HOME/.ssh/known_hosts"
sudo tee -a /root/.ssh/known_hosts < "$dir/guest-alias" >/dev/null
scp "${sshopt[@]}" "$dir/source-alias" "stack@$guest:/opt/stack/og-source-hostkey"
remote 'cat /opt/stack/og-source-hostkey >> ~/.ssh/known_hosts; sudo tee -a /root/.ssh/known_hosts < /opt/stack/og-source-hostkey >/dev/null'
getent ahostsv4 og-compute-b
remote "getent ahostsv4 '$source_name'"
timeout 30 virsh -c 'qemu+ssh://root@og-compute-b/system?keyfile=/opt/stack/og-migration-key' list
remote "timeout 30 virsh -c 'qemu+ssh://root@$source_name/system?keyfile=/opt/stack/og-migration-key' list"
sudo systemctl restart devstack@n-cpu.service
remote 'sudo systemctl restart devstack@n-cpu.service'
# Keep only the lab runner's transport identity for the following step.
install -m 0600 "$dir/id" "$HOME/.ssh/og-compute-b"
install -m 0600 "$dir/known_hosts" "$HOME/.ssh/og-compute-b-known-hosts"
echo 'REAL_NOVA_COMPUTE_HOSTS_REGISTERED=true'
