#!/usr/bin/env bash
set -euo pipefail
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "${OCTOGUARD_DISPOSABLE_VM:-}" == 1 && "$EUID" != 0 ]]
bin="$(realpath "${1:?binary}")"
script="$(realpath lab/pressure-guest.py)"
sudo apt-get update
sudo apt-get install -y --no-install-recommends qemu-system-x86 libvirt-daemon-system libvirt-clients virtinst cloud-image-utils qemu-utils dnsmasq-base
sudo systemctl start libvirtd
dir="$(mktemp -d)"
img=/var/lib/libvirt/images/octoguard-pressure
v() { sudo virsh --connect qemu:///system "$@"; }
[[ ! -e "$img" ]]
[[ -z "$(v list --all --name | grep -Fx og-pressure || true)" ]]
[[ -z "$(v net-list --all --name | grep -Fx og-pressure || true)" ]]
cleanup() { v destroy og-pressure >/dev/null 2>&1 || true; v undefine og-pressure >/dev/null 2>&1 || true; v net-destroy og-pressure >/dev/null 2>&1 || true; v net-undefine og-pressure >/dev/null 2>&1 || true; sudo rm -rf "$img"; rm -rf "$dir"; }
trap cleanup EXIT
ssh-keygen -q -t ed25519 -N "" -f "$dir/id"
pub="$(cat "$dir/id.pub")"
cat > "$dir/user-data" <<CLOUD
#cloud-config
hostname: og-pressure
ssh_pwauth: false
users:
  - name: lab
    shell: /bin/bash
    groups: [sudo]
    sudo: ["ALL=(ALL) NOPASSWD:ALL"]
    ssh_authorized_keys:
      - $pub
CLOUD
echo "instance-id: og-pressure" > "$dir/meta-data"
cloud-localds "$dir/seed.iso" "$dir/user-data" "$dir/meta-data"
cat > "$dir/network.xml" <<'XML'
<network><name>og-pressure</name><forward mode="nat"/><bridge name="virbr-ogp"/><ip address="192.168.245.1" netmask="255.255.255.0"><dhcp><range start="192.168.245.10" end="192.168.245.100"/><host mac="52:54:00:25:45:02" name="og-pressure" ip="192.168.245.2"/></dhcp></ip></network>
XML
v net-define "$dir/network.xml"; v net-start og-pressure
base=https://cloud-images.ubuntu.com/noble/current
curl --fail --retry 3 -L "$base/noble-server-cloudimg-amd64.img" -o "$dir/noble-server-cloudimg-amd64.img"
curl --fail --retry 3 -L "$base/SHA256SUMS" -o "$dir/SHA256SUMS"
(cd "$dir"; grep -E ' [*]?noble-server-cloudimg-amd64.img$' SHA256SUMS | sha256sum -c -)
sudo install -d -m 0755 "$img"
sudo install -m 0644 "$dir/noble-server-cloudimg-amd64.img" "$img/base.img"
sudo install -m 0644 "$dir/seed.iso" "$img/seed.iso"
sudo qemu-img create -f qcow2 -F qcow2 -b "$img/base.img" "$img/guest.qcow2" 12G
sudo chown libvirt-qemu:kvm "$img/guest.qcow2"
virt=qemu; if [[ -c /dev/kvm ]]; then virt=kvm; fi
sudo virt-install --connect qemu:///system --name og-pressure --virt-type "$virt" --memory 3072 --vcpus 2 --os-variant ubuntu24.04 --import --disk "path=$img/guest.qcow2,format=qcow2" --disk "path=$img/seed.iso,device=cdrom" --network network=og-pressure,mac=52:54:00:25:45:02 --graphics none --noautoconsole
opts=(-i "$dir/id" -o IdentitiesOnly=yes -o StrictHostKeyChecking=accept-new -o "UserKnownHostsFile=$dir/known_hosts" -o ConnectTimeout=5)
remote() { ssh "${opts[@]}" lab@192.168.245.2 "$@"; }
for i in $(seq 1 90); do if remote true >/dev/null 2>&1; then break; fi; sleep 3; done
remote cloud-init status --wait
remote "sudo apt-get update && sudo apt-get install -y openvswitch-switch iproute2 nftables python3 && sudo modprobe openvswitch && sudo modprobe nf_conntrack && sudo systemctl start openvswitch-switch"
scp "${opts[@]}" "$bin" lab@192.168.245.2:octoguard
scp "${opts[@]}" "$script" lab@192.168.245.2:pressure-guest.py
remote "echo disposable-nested-guest | sudo tee /run/octoguard-isolated-pressure-vm >/dev/null; sudo chmod 600 /run/octoguard-isolated-pressure-vm"
# The guest, not the Actions runner, owns the modified kernel table. The
# bounded test restores the original max in finally; VM destruction is
# the outer fallback even if SSH or the guest fails.
remote "sudo env OCTOGUARD_ISOLATED_PRESSURE_VM=1 timeout --signal=TERM 180 python3 pressure-guest.py ./octoguard" | tee pressure-evidence.jsonl
