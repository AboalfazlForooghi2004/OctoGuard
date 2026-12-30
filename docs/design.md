# Design and research gates

## Scope
One Linux kernel datapath, explicit exclusive zone ownership, fixed budgets. A zone identifier is local to its datapath/network namespace. Shared or unknown zones are not managed.

## Safety
Sum of planned limits must not exceed capacity minus reserve. Zero OVS limits mean unlimited. Planning is not enforcement: existing entries, unconfirmed allocations, other kernel users and concurrent updates can invalidate capacity assumptions. No automatic eviction or live writes in the first version.

## Prior art
- https://docs.openvswitch.org/en/latest/ref/ovs-dpctl.8/
- https://github.com/torvalds/linux/blob/master/net/openvswitch/conntrack.c
- https://github.com/torvalds/linux/blob/master/net/netfilter/nf_conntrack_core.c
- https://bugs.launchpad.net/neutron/+bug/2020358
- https://bugzilla.redhat.com/show_bug.cgi?id=2189924

Novelty is a hypothesis, not an established claim.

## Validation
Use a disposable VM with OVS kernel datapath and isolated tenants. Compare unlimited, static zone limits and tenant budgets under identical offered load. Record kernel and OVS versions, entry counts, healthy tenant connection success, setup latency, CPU, existing session survival and allocation failures. Repeat with recorded seeds. No benchmark results yet.

## Next steps
Reproduce exhaustion; validate zone accounting and enforcement; implement read-only OVS adapter; design safe reconciliation; investigate adaptive borrowing and OVN ownership.
