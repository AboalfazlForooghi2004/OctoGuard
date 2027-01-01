# Production readiness gates

Status: **production qualification / standalone and native OVN lab only**. This document is a release gate,
not a claim of production readiness. Production writes are not enabled.

## Supported experimental scope

One Linux kernel OVS datapath with explicitly provisioned positive limits,
exclusive ownership, and operator-maintained tenant/zone mappings. OVN discovery is read-only and returns opaque local allocation keys, not tenant identities. A separate [native OVN lab writer](ovn-writer.md) is restricted to enrolled compute ports and requires authenticated Neutron lookup. Production OVN, offload and userspace datapaths are not supported for writes. The
OVSDB guard checks known ownership markers and CT zone/default configuration;
absence of markers is not proof of exclusive ownership. The kernel capacity
check is an observation, not an atomic global reservation.

## Recovery drill

Use a root-owned private directory on a persistent local filesystem:
```sh
sudo install -d -m 0700 /var/lib/octoguard-lab
sudo ./octoguard -mode preflight
sudo ./octoguard -mode apply -config configs/example.json -adaptive \
    -allow-lab-write -journal /var/lib/octoguard-lab/transaction.json
# Only if the operation was interrupted and journal state is pending:
sudo ./octoguard -mode recover -allow-lab-write \
    -journal /var/lib/octoguard-lab/transaction.json
```

The journal records the exact baseline, ordered change set, boot/netns identity
and state. The journal is synced before the first mutation; terminal state is
published by atomic replacement. Recovery accepts only a valid prefix of
the original changes and refuses foreign drift or unsafe occupancy.
A failed recovery requires operator intervention. New apply operations are blocked by the fixed pending journal; terminal records are archived automatically. A reboot or recreated
datapath requires manual revalidation. OVS has no compare-and-swap API for
these appctl writes, so a concurrent external writer or new connections
between observations can defeat the safety checks.

## Explicit release gates

| Gate | Evidence / status |
|---|---|
| Unit tests, race detector, vet | CI |
| Real OVS admission and dry-run | CI, ten paired trials |
| Actual process crash after a real OVS write | CI SIGKILL drill |
| Known OVN ownership marker is denied | CI drill |
| Full global conntrack pressure and non-OVS traffic | Actual isolated saturation 256/256; see qualification evidence; representative production mix missing |
| Established TCP/NAT preservation during churn | Real FIP/SNAT/DNAT lab and 30-minute synthetic soak passed; staging workload still missing |
| Stable rate-limited controller | Bounded read-only shadow mode; autonomous writer missing |
| Authoritative OVN/Neutron mapping and lifecycle integration | Real OVN discovery; real Keystone/Neutron/Nova single-chassis native apply passed [CI run 52981542862](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/52981542862); multi-chassis and Nova lifecycle remain separate gates |
| Concurrent management ownership and restart/reboot tests | Controller restart and RAFT process failover passed; independent-host reboot and supported Neutron ownership missing |
| Independent kernel/OVS compatibility matrix and soak | Ubuntu 22.04/24.04/26.04 CI compatibility matrix; production soak remains missing |
| Production pilot with SLOs, incident and rollback drills | Missing |

## Pilot prerequisites

Provide a dedicated non-production OpenStack/OVN or OVS staging cluster, its
OVS/kernel/OVN/Neutron versions, topology, tenant/zone ownership source,
conntrack limits and workload/SLO baseline. Do not deploy this lab writer on
shared production datapaths. Establish a canary plan with the infrastructure
owner before enabling writes. No credentials are needed in this repository.

## Upstream basis

- Linux kernel conntrack sysctl reference:
  https://docs.kernel.org/networking/nf_conntrack-sysctl.html
- OVS 3.3.0 schema (Datapath.ct_zones, ct_zone_default_limit, CT_Zone.limit):
  https://github.com/openvswitch/ovs/blob/v3.3.0/vswitchd/vswitch.ovsschema
- OVN 24.03 controller uses dynamic zone allocation and ovn-remote configuration:
  https://github.com/ovn-org/ovn/blob/v24.03.0/controller/ovn-controller.c

### OVN version boundary

Native `ct-zone-limit` is documented in OVN 25.03 but not in the checked
24.03.0 or 24.03.6 upstream NB documentation. The Ubuntu 24.04 lab exercises
discovery only. See [ADR 0002](adr/0002-ovn-ownership.md) for the restricted
control-plane design; no fallback to direct datapath writes is allowed.

## Qualification increment

The enhanced qualification workflow tests actual OVN two-chassis binding
overlap and relocation in isolated network namespaces on a disposable VM,
with a Neutron API contract fixture. This is not a Nova live migration, nor
independent physical compute hosts. The real OpenStack job separately tests
foreign project credentials and controller restart. Bounded synthetic OVS
soak records actual admissions, established TCP continuity and observed
kernel conntrack peak. It deliberately does not exhaust the global kernel
table. Results must be compared with the artifacts, not inferred from the
presence of tests. Production writes remain lab-only.

See [qualification-evidence.md](qualification-evidence.md) for exact branch-level CI evidence, including real Nova migration, global saturation, and writer transport containment. See [staging-qualification.md](staging-qualification.md) for read-only evidence verification. Neither lab UID filtering nor staged accounting establishes server-side scoped authorization or production readiness.
