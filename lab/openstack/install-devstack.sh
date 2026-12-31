#!/usr/bin/env bash
# For fresh disposable Ubuntu GitHub-hosted VM only.
set -euo pipefail
[[ "${OCTOGUARD_DISPOSABLE_VM:-}" == 1 && "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "$EUID" != 0 ]]
sudo -n true
sudo apt-get update
sudo apt-get check
# Hosted Noble includes PGDG's postgresql-common, but DevStack's distro
# postgresql-server-dev-all requires the exact Ubuntu common version.
# The lab uses MySQL; remove only the conflicting preinstalled DB packages
# on this fresh, disposable runner. Do not modify real infrastructure.
if dpkg-query -W -f='${Version}' postgresql-common 2>/dev/null | grep -q pgdg; then
  sudo tee /etc/apt/preferences.d/octoguard-no-pgdg >/dev/null <<'PIN'
Package: *
Pin: version *pgdg*
Pin-Priority: -1
PIN
  sudo env DEBIAN_FRONTEND=noninteractive apt-get purge -y postgresql-common postgresql-client-common
  sudo apt-get update
  sudo env DEBIAN_FRONTEND=noninteractive apt-get install -y postgresql-server-dev-all
fi
sudo install -d -o "$(id -un)" -g "$(id -gn)" /opt/stack
[[ ! -e /opt/stack/devstack ]]
git clone --depth 1 --branch stable/2026.2 https://opendev.org/openstack/devstack.git /opt/stack/devstack
cd /opt/stack/devstack
git rev-parse HEAD | tee "$GITHUB_WORKSPACE/devstack-revision.txt"
password="$(openssl rand -hex 18)"
echo "::add-mask::$password"
# Hosted Noble ships MySQL with a documented initial root password.
# Rotate only the local disposable instance to the per-run DevStack secret.
if command -v mysql >/dev/null && systemctl list-unit-files mysql.service --no-legend | grep -q '^mysql.service'; then
  sudo systemctl start mysql.service
  if sudo mysql --protocol=socket -uroot -e 'SELECT 1' >/dev/null 2>&1; then
    printf "ALTER USER 'root'@'localhost' IDENTIFIED BY '%s';\n" "$password" | sudo mysql --protocol=socket -uroot
  else
    printf "ALTER USER 'root'@'localhost' IDENTIFIED BY '%s';\n" "$password" | sudo env MYSQL_PWD=root mysql --protocol=socket -uroot
  fi
  sudo env MYSQL_PWD="$password" mysql -h127.0.0.1 -uroot -e 'SELECT 1' >/dev/null
fi
umask 077
cat > local.conf <<CONF
[[local|localrc]]
ADMIN_PASSWORD=$password
DATABASE_PASSWORD=$password
RABBIT_PASSWORD=$password
SERVICE_PASSWORD=$password
DEST=/opt/stack
LOGFILE=/opt/stack/logs/stack.sh.log
LOG_COLOR=False
Q_AGENT=ovn
Q_ML2_PLUGIN_MECHANISM_DRIVERS=ovn
Q_ML2_PLUGIN_TYPE_DRIVERS=local,flat,vlan,geneve
Q_ML2_TENANT_NETWORK_TYPE=geneve
OVN_BUILD_FROM_SOURCE=True
Q_BUILD_OVS_FROM_GIT=True
OVN_BRANCH=v26.03.0
OVS_BRANCH=v3.7.1
LIBVIRT_TYPE=qemu
disable_service horizon cinder c-api c-sch c-vol swift s-proxy s-object s-container s-account tempest tls-proxy
enable_service ovn-northd ovn-controller q-ovn-agent q-svc
disable_service q-agt q-l3 q-dhcp q-meta
CONF
# DevStack changes system networking/services, so never run on a shared host.
./stack.sh

# Source-built OVN uses /usr/local/var/run rather than the distro path.
# Alias only on this disposable runner, after verifying the actual sockets.
for db in ovnnb_db.sock ovnsb_db.sock; do
  sudo test -S "/usr/local/var/run/ovn/$db"
done
sudo install -d /var/run/ovn
for db in ovnnb_db.sock ovnsb_db.sock; do
  if sudo test "/var/run/ovn/$db" -ef "/usr/local/var/run/ovn/$db"; then continue; fi
  sudo test ! -e "/var/run/ovn/$db"
  sudo ln -s "/usr/local/var/run/ovn/$db" "/var/run/ovn/$db"
done

# OctoGuard qualification overlay. Neutron regenerates the complete LSP
# options map on port updates. Preserve only the independently managed
# native CT limit; never preserve arbitrary stale binding options.
# This is a lab dependency, not an upstream-supported deployment mechanism.
python3 - <<'PY'
from pathlib import Path
import py_compile
p = Path("/opt/stack/neutron/neutron/plugins/ml2/drivers/ovn/mech_driver/ovsdb/commands.py")
s = p.read_text()
start = s.index("class SetLSwitchPortCommand(")
end = s.index("\nclass ", start + 1)
part = s[start:end]
anchor = "        for col, val in columns.items():\n            setattr(port, col, val)\n"
assert part.count(anchor) == 1, "Unsupported Neutron command layout"
replacement = """        # OctoGuard lab: preserve native quota across Neutron port updates.
        # Verify the original map in the same IDL transaction so concurrent
        # NB CAS updates cause a retry, not a lost update.
        if ('options' in columns and
                getattr(port, 'type', '') == '' and
                columns.get('type', '') == ''):
            port.verify('options')
            current_options = dict(port.options)
            new_options = dict(columns['options'])
            if 'ct-zone-limit' in current_options:
                new_options.setdefault('ct-zone-limit',
                                       current_options['ct-zone-limit'])
            columns['options'] = new_options

""" + anchor
p.write_text(s[:start] + part.replace(anchor, replacement) + s[end:])
py_compile.compile(str(p), doraise=True)
PY
git -C /opt/stack/neutron rev-parse HEAD | tee "$GITHUB_WORKSPACE/neutron-revision.txt"
git -C /opt/stack/neutron diff --check
git -C /opt/stack/neutron diff -- neutron/plugins/ml2/drivers/ovn/mech_driver/ovsdb/commands.py > "$GITHUB_WORKSPACE/neutron-quota-overlay.patch"
# Restart all Neutron server-side writers to load the same implementation.
sudo systemctl restart devstack@neutron-api.service devstack@neutron-periodic-workers.service devstack@neutron-rpc-server.service devstack@neutron-ovn-maintenance-worker.service
(
  set +u
  source /opt/stack/devstack/openrc admin admin
  set -u
  for i in $(seq 1 60); do
    if openstack port list -f value >/dev/null 2>&1; then exit 0; fi
    sleep 2
  done
  exit 1
)
