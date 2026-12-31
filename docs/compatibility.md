# Runtime compatibility

OctoGuard does not decide that a feature works just because a product version
is above a threshold. Distro backports, mixed versions and kernel/datapath
differences make that unsafe.

## Inspect a host without mutation

```sh
octoguard -mode capabilities
octoguard -mode auto-inspect
```

`capabilities` prints JSON with the live daemon version, kernel release,
OVSDB schema version, ownership evidence, registered commands, actual
accounting result, observed kernel counter availability, and selected read
backend. It never calls a mutating command. A diagnostic report can contain
unavailable/unknown capabilities while the command itself succeeds. Treat
only the reported states as evidence; this is not authorization.

`auto-inspect` returns the selected backend and observations. It refuses
ambiguous ownership or incomplete probes instead of silently treating OVN as
standalone. The explicit `inspect` and `ovn-inspect` commands remain available
for deliberate read-only diagnosis.

| Evidence | Selected backend |
|---|---|
| OVS accounting works, standalone ownership checks pass | standalone-ovs |
| OVN marker or responsive controller, and local zone discovery works | ovn-read-only |
| Other orchestrator or OVSDB-managed zone configuration | ovs-read-only |
| Unknown ownership, missing/failed accounting, OVN discovery unavailable | blocked |

Write eligibility is separate: standalone lab mode requires registered
`ct-set-limits`, successful live accounting, readable kernel counters, and
positive ownership evidence. A registered command does not prove a successful
write; actual writes are still protected by the existing lock, journal,
policy, live ownership guard and verification. Recovery does not require
readable kernel capacity counters, but must satisfy ownership and zone
accounting checks. Production writes remain disabled; the separate native OVN lab writer does not use this standalone path.

## Schema variants

The runtime reads the live OVSDB schema via `ovsdb-client get-schema
Open_vSwitch` on the same default local OVSDB socket used by ovs-vsctl.
OVS 2.17 has CT zone timeout-policy rows but does not have
`CT_Zone.limit` or `Datapath.ct_zone_default_limit`.
OVS 3.3 has both. Query the optional default-limit column only when the
schema proves it exists; do not treat errors as absence. On both variants,
a nonempty CT zone map is conservatively treated as OVSDB-managed.
Unknown or malformed schema/ownership results are fail-closed.

## OVN native control plane

OVN 25.03 introduced native `ct-zone-limit` semantics. The option is stored
in a string map, so the existence of a map key, a version string, or
acceptance of an NB transaction does not prove convergence. The runtime
reports native semantics as unknown by default; the separate [native OVN lab writer](ovn-writer.md) requires observed native convergence and explicit opt-in.
On a host with read access to the NB database, an operator can optionally run

```sh
octoguard -mode capabilities -ovn-native-port <local-logical-port>
```

It reports `observed-converged` only if a positive explicit NB port option
matches the local OVN allocation and explicit OVS limit with a repeat NB read.
This does not prove causality, all-object compatibility, or write authorization.
The disposable CI lab separately tests whether an explicit NB limit
actually appears on the local zone; a separate lab tests the OctoGuard native writer.

## Compatibility matrix

CI targets Ubuntu 22.04, 24.04 and 26.04 with distribution-provided
OVS/OVN and records actual kernel, daemon and schema versions. Each target
runs the full standalone OVS lab and separate OVN discovery/ownership lab.
The 26.04 job additionally requires native NB limit convergence.
Go stable and oldstable run unit/race/vet tests separately. See workflow
artifacts and results for measured outcomes; adding a job does not itself
qualify a platform.

This matrix is a laboratory compatibility screen, not multi-host production
qualification. The Neutron project/port ownership adapter is restricted to explicitly enrolled compute ports; real Neutron and migration remain unqualified. Different kernel configurations, userspace/DPDK datapaths,
custom OVSDB sockets, remote NB endpoints and distro backports remain
unqualified.

## Upstream references
- [OVS 2.17 schema](https://github.com/openvswitch/ovs/blob/v2.17.0/vswitchd/vswitch.ovsschema)
- [OVS 3.3 schema](https://github.com/openvswitch/ovs/blob/v3.3.0/vswitchd/vswitch.ovsschema)
- [OVS unixctl listing](https://github.com/openvswitch/ovs/blob/v2.17.0/lib/unixctl.c)
- [OVN 25.03 NB documentation](https://github.com/ovn-org/ovn/blob/v25.03.0/ovn-nb.xml)

## Measured initial matrix (2026-12-31)

[CI run 52932720549](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/52932720549)
passed all eight jobs, including both Go matrices. Actual package versions
and kernel releases below are from the job logs, not inferred from OS labels.

| Runner | Kernel (standalone lab) | OVS / OVSDB schema | OVN | Standalone lab | OVN read-only | Native NB limit 123 converged |
|---|---|---|---|---|---|---|
| ubuntu-22.04 | 6.8.0-1077-azure | 2.17.12 / 8.3.0 | 22.03.8 | Pass | Pass | No (not observed) |
| ubuntu-24.04 | 7.0.0-1020-azure | 3.3.9 / 8.5.1 | 24.03.8 | Pass | Pass | No (not observed) |
| ubuntu-26.04 | 7.0.0-1024-azure | 3.7.1 / 8.8.0 | 26.03.0 | Pass | Pass | Yes |

The 24.04 OVN job ran kernel 7.0.0-1018-aws; all other OVN kernel releases
matched the standalone rows. In every standalone lab, the 10x bounded
concurrent workload admitted 20/100 hot requests with static quota and
100/100 with adaptive quota; both healthy tenants admitted 40/40 in adaptive
mode. Native NB test was executed by the disposable test harness, never by
OctoGuard. Failure to observe convergence in the tested interval is not a
universal claim about all backports or configurations.
