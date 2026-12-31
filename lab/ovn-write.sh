#!/bin/bash
# Called only on the disposable modern OVN CI chassis after discovery.
set -euo pipefail
[[ "${OCTOGUARD_DISPOSABLE_VM:-}" == 1 && "$EUID" == 0 ]]
bin="$(realpath "${1:?compiled binary required}")"
p1=00000000-0000-0000-0000-000000000001
p2=00000000-0000-0000-0000-000000000002
host="$(ovn-sbctl get Chassis octoguard-ci hostname | tr -d '"')"
for p in "$p1" "$p2"; do
  ovn-nbctl lsp-add og-switch "$p"
  ovn-nbctl lsp-set-addresses "$p" "02:00:00:00:01:${p: -2} 10.78.1.$((10+${p: -1}))"
  ovn-nbctl set Logical_Switch_Port "$p" options:ct-zone-limit=20 options:octoguard-test=preserved 'external_ids:"neutron:revision_number"=1' 'external_ids:"neutron:device_owner"="compute:nova"' 'external_ids:"neutron:project_id"=project-a' "external_ids:\"neutron:host_id\"=\"$host\""
  ovs-vsctl add-port br-int "og-p${p: -1}" -- set Interface "og-p${p: -1}" type=internal external_ids:iface-id="$p"
done
tmp="$(mktemp -d)"
trap 'if [[ -n "${server:-}" ]]; then kill "$server" 2>/dev/null || true; fi; rm -rf "$tmp"' EXIT
cat > "$tmp/api.py" <<'PY'
import json,sys
from http.server import BaseHTTPRequestHandler,HTTPServer
class H(BaseHTTPRequestHandler):
 def do_GET(self):
  p=self.path.rsplit("/",1)[-1]
  if self.headers.get("X-Auth-Token")!="lab-token" or p not in sys.argv[2:]:
   self.send_error(403);return
  data=json.dumps({"port":{"id":p,"project_id":"project-a","binding:host_id":sys.argv[1],"device_owner":"compute:nova","binding:vif_type":"ovs","binding:vnic_type":"normal","status":"ACTIVE","revision_number":1,"binding:profile":{}}}).encode()
  self.send_response(200);self.send_header("Content-Type","application/json");self.send_header("Content-Length",str(len(data)));self.end_headers();self.wfile.write(data)
HTTPServer(("127.0.0.1",18765),H).serve_forever()
PY
python3 "$tmp/api.py" "$host" "$p1" "$p2" >"$tmp/api.log" 2>&1 &
server=$!
export OS_NETWORK_ENDPOINT=http://127.0.0.1:18765/v2.0 OS_AUTH_TOKEN=lab-token
printf '{"capacity":100,"reserve":20,"tenants":[{"project_id":"project-a","ports":["%s","%s"],"budget":60}]}\n' "$p1" "$p2" >"$tmp/policy.json"
install -d -m 0700 /var/lib/octoguard-lab
for i in $(seq 1 40); do
  if "$bin" -mode ovn-plan -allow-ovn-lab-write -config "$tmp/policy.json" >"$tmp/plan.json" 2>"$tmp/error"; then break; fi
  sleep 1
done
"$bin" -mode ovn-plan -allow-ovn-lab-write -config "$tmp/policy.json" | tee ovn-write-plan.json
# A different project must be refused.
sed 's/project-a/project-b/' "$tmp/policy.json" >"$tmp/wrong.json"
if "$bin" -mode ovn-plan -allow-ovn-lab-write -config "$tmp/wrong.json"; then exit 1; fi
# Stop the process after the actual atomic NB transaction succeeds; pending
# intent survives. No direct dpctl writes are performed.
real="$(command -v ovsdb-client)"
mkdir "$tmp/shim"
cat > "$tmp/shim/ovsdb-client" <<SH
#!/bin/sh
"$real" "\$@"
rc=\$?
case "\$3" in
  *'"op":"update"'*) if [ "\$rc" -eq 0 ]; then kill -KILL "\$PPID"; fi;;
esac
exit "\$rc"
SH
chmod 700 "$tmp/shim/ovsdb-client"
set +e
PATH="$tmp/shim:$PATH" "$bin" -mode ovn-apply -allow-ovn-lab-write -config "$tmp/policy.json"
rc=$?
set -e
[[ "$rc" == 137 ]]
journal=/var/lib/octoguard-lab/ovn-transaction.json
python3 - "$journal" <<'PY'
import json,sys
assert json.load(open(sys.argv[1]))["State"]=="pending"
PY
for i in $(seq 1 30); do
  if "$bin" -mode ovn-plan -allow-ovn-lab-write -config "$tmp/policy.json" >"$tmp/after.json" 2>/dev/null; then break; fi
  sleep 1
done
if "$bin" -mode ovn-apply -allow-ovn-lab-write -config "$tmp/policy.json"; then exit 1; fi
"$bin" -mode ovn-recover -allow-ovn-lab-write
for p in "$p1" "$p2"; do [[ "$(ovn-nbctl get Logical_Switch_Port "$p" options:ct-zone-limit | tr -d '"')" == 20 ]]; done
"$bin" -mode ovn-apply -allow-ovn-lab-write -config "$tmp/policy.json" | tee ovn-write-applied.json
for p in "$p1" "$p2"; do
 [[ "$(ovn-nbctl get Logical_Switch_Port "$p" options:ct-zone-limit | tr -d '"')" == 30 ]]
 [[ "$(ovn-nbctl get Logical_Switch_Port "$p" options:octoguard-test | tr -d '"')" == preserved ]]
done
python3 - "$journal" <<'PY'
import json,sys
assert json.load(open(sys.argv[1]))["State"]=="committed"
print("OVN_NATIVE_ATOMIC_APPLY_RECOVERY=true (Neutron API contract fixture)")
PY

# Preserve the real API-contract fixture during the multi-chassis drill.
bash "$(dirname "$0")/ovn-mobility.sh" "$bin" "$tmp/policy.json" "$p1" "$p2"
