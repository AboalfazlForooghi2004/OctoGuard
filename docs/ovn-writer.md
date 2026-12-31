# Experimental Neutron / native OVN writer

Scope: **single local chassis, explicitly enrolled ordinary compute VIFs,
disposable lab only. Not a production writer.**

The Neutron client reads GET /v2.0/ports/{uuid} using an explicitly supplied
network endpoint and pre-issued scoped token (no credentials in policy or
journal). It requires HTTPS except explicit loopback lab mode, refuses
redirects, and validates project, revision, owner, binding host, VIF type,
status and an empty binding profile. The NB logical port name must equal the
Neutron port ID; its Neutron revision, project, device owner and binding host external IDs must match.
The SB binding must be up on the local chassis alone (no additional/requested
additional chassis). Local CT zone mapping and existing positive native NB
limit must already converge. Routers, NAT, non-compute, unknown and migrating
ports are not enrolled.

Quota is per enrolled project on one chassis, not global project quota.
The operator must reserve headroom for unenrolled/shared traffic. Static or
adaptive allocation preserves fixed project budgets and rejects targets below
observed occupancy. The kernel capacity check is not an atomic reservation.

```sh
# On a disposable native-capable OVN lab only. Obtain the scoped token
# separately; do not put it in a repository or command argument.
export OS_NETWORK_ENDPOINT=https://neutron.example/v2.0
# Set OS_AUTH_TOKEN using your approved credential workflow.
octoguard -mode ovn-plan -config configs/ovn-example.json -adaptive
sudo --preserve-env=OS_NETWORK_ENDPOINT,OS_AUTH_TOKEN octoguard \
  -mode ovn-apply -allow-ovn-lab-write -config configs/ovn-example.json -adaptive
# If a pending journal remains:
sudo --preserve-env=OS_NETWORK_ENDPOINT,OS_AUTH_TOKEN octoguard \
  -mode ovn-recover -allow-ovn-lab-write
```

The example UUIDs and project are placeholders. Provision the positive native
limits independently before running. Only the default local NB/SB sockets
are supported in this increment. A private root-owned
/var/lib/octoguard-lab directory must exist. The host-wide lock also excludes
the standalone writer. The journal stores full NB/SB identity, before/after
options, policy and boot/netns identity, fsyncs before mutation and blocks new
applies while pending. A recovery first verifies the exact current state;
then it can conditionally restore previous NB options if occupancy permits.
Terminal records are archived.

One OVSDB transaction contains zero-timeout wait conditions for every
enrolled NB row and updates only the options maps, preserving unrelated
keys. This makes the NB change atomic; it **does not** make Neutron, SB,
chassis convergence or packet admission atomic. Re-reads reduce but cannot
eliminate the race with a migration or external writer. On drift or ambiguous
convergence the journal remains pending; do not force recovery. No fallback
to local dpctl writes.

Fast CI uses actual OVS/OVN and an HTTP Neutron API contract fixture, not a live
OpenStack deployment. A separate [real OpenStack lab](openstack-live-lab.md) provisions DevStack and requires its own observed passing run. A real Neutron service, RBAC/Keystone, multi-chassis
migration, router HA, global pressure, and production pilot/soak are still
required. Do not treat passing this lab as production approval.

References: [Neutron Networking API](https://docs.openstack.org/api-ref/network/v2/),
[OVN NB schema](https://github.com/ovn-org/ovn/blob/v26.03.0/ovn-nb.ovsschema),
[OVN SB schema](https://github.com/ovn-org/ovn/blob/v26.03.0/ovn-sb.ovsschema),
[RFC 7047 OVSDB operations](https://www.rfc-editor.org/rfc/rfc7047).
