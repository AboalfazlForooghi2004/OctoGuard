#!/usr/bin/env bash
# Real Neutron router NAT with two Nova guests; dedicated GitHub-hosted DevStack only.
set -euo pipefail
[[ "${OCTOGUARD_DISPOSABLE_VM:-}" == 1 && "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "$EUID" != 0 ]]
bin="$(realpath "${1:?OctoGuard binary}")"
cd /opt/stack/devstack
set +u; source openrc admin admin; set -u
cd "$GITHUB_WORKSPACE"
work="$(mktemp -d)"
listener=""
trap 'if [[ -n "$listener" ]]; then kill "$listener" 2>/dev/null || true; fi; rm -rf "$work"' EXIT
ext="$(openstack network list --external -f value -c ID | head -n1)"
[[ -n "$ext" ]]
image="$(openstack image list --status active -f value -c ID -c Name | awk 'tolower($0) ~ /cirros/ {print $1; exit}')"
[[ -n "$image" ]]
project="$(openstack token issue -f value -c project_id)"
net="$(openstack network create octoguard-nat -f value -c id)"
sub="$(openstack subnet create --network "$net" --subnet-range 10.214.32.0/24 octoguard-nat-subnet -f value -c id)"
router="$(openstack router create octoguard-nat-router -f value -c id)"
openstack router set --external-gateway "$ext" "$router"
openstack router add subnet "$router" "$sub"
openstack router show "$router" -f json > nat-router.json
sg="$(openstack security group create octoguard-nat-sg -f value -c id)"
openstack security group rule create --protocol tcp --dst-port 22 "$sg" >/dev/null
ssh-keygen -q -t ed25519 -N "" -f "$work/id"
openstack keypair create --public-key "$work/id.pub" octoguard-nat >/dev/null
p1="$(openstack port create --network "$net" --security-group "$sg" octoguard-nat-fip -f value -c id)"
p2="$(openstack port create --network "$net" --security-group "$sg" octoguard-nat-snat -f value -c id)"
for p in "$p1" "$p2"; do openstack server create --wait --image "$image" --flavor m1.tiny --key-name octoguard-nat --nic "port-id=$p" "octoguard-nat-$p" -f value -c id; done
fip="$(openstack floating ip create --port "$p1" "$ext" -f value -c floating_ip_address)"
[[ -n "$fip" ]]
sshopt=(-i "$work/id" -o IdentitiesOnly=yes -o StrictHostKeyChecking=accept-new -o "UserKnownHostsFile=$work/known_hosts" -o ConnectTimeout=5 -o BatchMode=yes)
for i in $(seq 1 60); do if ssh "${sshopt[@]}" "cirros@$fip" true; then break; fi; sleep 2; done
hostip="$(ip -4 -o addr show dev br-ex | awk 'NR==1 {split($4,a,"/"); print a[1]}')"
[[ -n "$hostip" ]]
# On this isolated host, record the actual TCP peer of an outbound guest request.
python3 -u - "$hostip" > nat-observed-peer.txt <<'PY' &
import http.server, sys
class Handler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        print(self.client_address[0], flush=True)
        self.send_response(200); self.end_headers(); self.wfile.write(b"octoguard-nat\n")
http.server.HTTPServer((sys.argv[1], 18091), Handler).serve_forever()
PY
listener=$!
# DNAT inbound SSH, reverse SNAT, and outbound FIP source mapping.
ssh "${sshopt[@]}" "cirros@$fip" "wget -qO- http://$hostip:18091/" | grep -Fx octoguard-nat
grep -Fx "$fip" nat-observed-peer.txt
# Test ordinary SNAT with no FIP on the second VM, using the first as jump host.
p2ip="$(openstack port show "$p2" -f json | python3 -c 'import json,sys; print(json.load(sys.stdin)["fixed_ips"][0]["ip_address"])')"
gw="$(python3 -c 'import json; print(json.load(open("nat-router.json"))["external_gateway_info"]["external_fixed_ips"][0]["ip_address"])')"
[[ -n "$p2ip" && -n "$gw" ]]
# Cirros guest-to-guest SSH is possible via the provisioned private key
# on the client, without copying the key into either VM.
jump="ssh -i $work/id -o IdentitiesOnly=yes -o StrictHostKeyChecking=yes -o UserKnownHostsFile=$work/known_hosts -W %h:%p cirros@$fip"
for i in $(seq 1 30); do if ssh "${sshopt[@]}" -o "ProxyCommand=$jump" "cirros@$p2ip" true; then break; fi; sleep 2; done
ssh "${sshopt[@]}" -o "ProxyCommand=$jump" "cirros@$p2ip" "wget -qO- http://$hostip:18091/" | grep -Fx octoguard-nat
grep -Fx "$gw" nat-observed-peer.txt
# Capture native NAT rows and exact read-only OVS accounting after traffic.
sudo ovn-nbctl lr-nat-list "neutron-$router" > nat-nb.txt
sudo "$bin" -mode ovn-inspect > nat-ovn-accounting.json
printf "%s\n" REAL_FIP_DNAT=true REAL_FIP_SOURCE_NAT=true REAL_ROUTER_SNAT=true | tee nat-result.txt
