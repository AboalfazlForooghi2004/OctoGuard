# ADR 0001: Standalone, explicitly owned OVS zones

Status: accepted for MVP, not production.

Use standalone kernel OVS, preconfigured nonzero explicit zone limits and a
manually supplied ownership policy. No changes to the default limit. OVS 3.3
dpctl rejects writes when limits are database-managed; never bypass that check.

Use fixed per-tenant budgets and intra-tenant adaptive allocation: distribute
observed occupancy plus equal unused headroom. There is no inter-tenant
borrowing, because live entries cannot be instantly reclaimed without eviction.
This does not guarantee capacity isolation at kernel allocation time.

Apply is explicitly opt-in, decreases before increases, checks occupancy and
config drift and verifies writes. A local lock excludes cooperating OctoGuard
processes, not other operators. A durable pre-write journal records the previous
and desired limits. Automatic rollback is best effort; stops rather than
overwriting drift or shrinking below observed usage. No flush, eviction,
sysctl changes, default changes or automatic OVN writes.

Counts reported by OVS nf_conncount are not authoritative for all unconfirmed
allocations. A single owner must provision all managed zones before workloads,
reserve unmanaged headroom and serialize other writers. Abrupt process/host
failure may require manual recovery from the journal.
