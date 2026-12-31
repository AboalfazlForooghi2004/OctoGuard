# ADR 0002: OVN owns the lifecycle of OVN conntrack zones

Status: accepted (experimental single-chassis native writer; production deferred).

## Evidence

- OVN 24.03's controller allocates and frees local CT zones dynamically; its
  `ct-zone-list` command exposes opaque owner strings and zone numbers.
  [Pinned source](https://github.com/ovn-org/ovn/blob/v24.03.0/controller/ovn-controller.c).
- OVN 24.03.0 and 24.03.6 NB documentation does not expose
  `ct-zone-limit`. OVN 25.03.0 does expose native limit configuration for
  logical ports, switches and routers.
  [24.03](https://github.com/ovn-org/ovn/blob/v24.03.6/ovn-nb.xml),
  [25.03](https://github.com/ovn-org/ovn/blob/v25.03.0/ovn-nb.xml).
- The Neutron OVN client names logical switch ports using Neutron port IDs:
  [source](https://github.com/openstack/neutron/blob/master/neutron/plugins/ml2/drivers/ovn/mech_driver/ovsdb/ovn_client.py).
  This does not establish project ownership of arbitrary CT allocation keys,
  router NAT zones, shared networks or per-chassis replicas.

## Decision

Use a read-only OVN controller discovery adapter and targeted OVS accounting.
Never directly write datapath limits under OVN/Neutron ownership. For the experimental
writer, first qualify versions with native NB `ct-zone-limit` support; apply
logical object policies through the CMS-approved control plane, not numeric
local zones. A change in OVN NB may propagate across multiple chassis and
has a different consistency model from a local OVS appctl write.

## Required implementation before enabling production OVN writes

1. Authenticate to Neutron using a least-privilege service identity and
   resolve port and router IDs to project IDs; classify shared/infra and
   unmapped zones separately. Never infer project from an opaque identifier.
2. Collect per-chassis mappings and counts with freshness, verify binding and
   migration state, reconcile duplicate/multi-chassis observations.
3. Define whether quota is per project per chassis or globally shared. Reserve
   capacity for overlapping placements during migration.
4. Manage only explicitly enrolled logical objects and preserve unrelated
   options; use OVSDB conditional transactions or approved CMS interface,
   record intent and verify NB/SB/chassis convergence.
5. Test quota decrease, tenant churn, migration, router HA, retries/leader
   failure and rollback; require production-owner approval and a canary.

No fallback to datapath writes is permitted if native support is missing.

The [experimental writer](../ovn-writer.md) implements a restricted subset of
these requirements for explicitly enrolled, exclusively bound compute ports.
Real Neutron deployment, migration, router HA, global budgets and production
owner approval remain release gates.
