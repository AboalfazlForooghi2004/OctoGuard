# Prior art and feasibility

| Source | Finding | Implication |
| --- | --- | --- |
| [Linux OVS conntrack](https://github.com/torvalds/linux/blob/master/net/openvswitch/conntrack.c) | Zone limits checked around commit | A limit is not a hard guarantee against allocation pressure |
| [Linux conntrack core](https://github.com/torvalds/linux/blob/master/net/netfilter/nf_conntrack_core.c) | Shared allocation and early drop | Reserve headroom; measure actual counts |
| [OVS v3.3.0 dpctl](https://github.com/openvswitch/ovs/blob/v3.3.0/lib/dpctl.c) | Explicit datapath, zone tuples, database ownership protection | Use standalone OVS only for writes |
| [OVS v3.3.0 system tests](https://github.com/openvswitch/ovs/blob/v3.3.0/tests/system-traffic.at) | Explicit query yields inherited limits; unfiltered query lists explicit overrides | Do not infer zone discovery or zero occupancy |
| [OVN NB schema](https://www.ovn.org/support/dist-docs/ovn-nb.5.html) | Per logical switch, port and router limits | Do not compete with OVN's controller |
| [Red Hat RFE 2189924](https://bugzilla.redhat.com/show_bug.cgi?id=2189924) | Discusses aggregate per-tenant vs per-port budgets | Motivates project-aware policy |
| [Neutron bug 2020358](https://bugs.launchpad.net/neutron/+bug/2020358) | Referenced by RFE above; direct page access blocked | No claim about current issue status |
| [nftables connlimits](https://wiki.nftables.org/wiki-nftables/index.php/Connlimits) | Rule-level connection counting | Existing alternative primitive |
| [Calico #8934](https://github.com/projectcalico/calico/issues/8934) | Reports overlay-related conntrack pressure | Distinct workload; not proof of tenant isolation |

A literature/code search does not establish worldwide novelty. No peer-reviewed
evaluation of this implementation yet. Compare with native static OVS limits;
the initial hypothesis is improved utilization of a fixed tenant budget under
skew, not invention of conntrack limiting. Future OpenStack mapping and
pre-allocation admission need separate research and validation.
