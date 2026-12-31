#!/usr/bin/env bash
# For fresh disposable Ubuntu GitHub-hosted VM only.
set -euo pipefail
[[ "${OCTOGUARD_DISPOSABLE_VM:-}" == 1 && "${GITHUB_ACTIONS:-}" == true && "$EUID" != 0 ]]
sudo -n true
# Hosted images can contain older installed library revisions than their
# current package index. Reconcile only the disposable runner before DevStack.
sudo apt-get update
sudo apt-mark showhold
sudo env DEBIAN_FRONTEND=noninteractive apt-get -y --with-new-pkgs -o Dpkg::Options::=--force-confold upgrade
sudo apt-get check
sudo install -d -o "$(id -un)" -g "$(id -gn)" /opt/stack
[[ ! -e /opt/stack/devstack ]]
git clone --depth 1 --branch stable/2026.2 https://opendev.org/openstack/devstack.git /opt/stack/devstack
cd /opt/stack/devstack
git rev-parse HEAD | tee "$GITHUB_WORKSPACE/devstack-revision.txt"
password="$(openssl rand -hex 18)"
echo "::add-mask::$password"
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
OVN_BUILD_FROM_SOURCE=False
Q_BUILD_OVS_FROM_GIT=False
LIBVIRT_TYPE=qemu
disable_service horizon cinder c-api c-sch c-vol swift s-proxy s-object s-container s-account tempest tls-proxy
enable_service ovn-northd ovn-controller q-ovn-agent q-svc
disable_service q-agt q-l3 q-dhcp q-meta
CONF
# DevStack changes system networking/services, so never run on a shared host.
./stack.sh
