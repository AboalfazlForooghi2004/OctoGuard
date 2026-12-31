# ADR: Neutron owns the persistent OVN port quota

Status: proposed; production gate remains closed.

## Context
The experimental native writer replaces only the ct-zone-limit option with exact-row compare-and-swap, but Neutron's ML2/OVN port-update path can replace the entire options map. A periodic repair cannot prevent a transient unlimited interval. The DevStack overlay is a test fixture, not an upstream contract.

## Decision
Require an explicitly supported Neutron extension/mechanism-driver contract that persists an administrator-controlled positive integer quota in Neutron's authoritative state, validates project/port ownership and revision, and renders it in every supported OVN port create/update/rebuild/migration path. An adapter must reject unsupported versions or absent capabilities before any write. Operators must not deploy the test overlay to production.

Do not grant an untrusted scheduler direct NB write access. A fixed enrolled writer is defense in depth, not an OVN server-side authorization boundary. Prefer a supported scoped API; validate actual service policy and database permissions separately.

## Acceptance
Test creation, unrelated port updates, binding changes, live migration, controller restart, database replay, delete/recreate and concurrent revision conflicts without an unbounded quota interval; run on each declared supported version. Reject foreign projects, stale plans, zero/unset quota, unauthorized field changes and unknown capability. Demonstrate HA and staged rollback in independently hosted infrastructure. Track upstream approval separately from a local prototype.

## Consequence
Until these gates have evidence, native enforcement remains experimental and production use is blocked. Read-only accounting can be evaluated separately.
