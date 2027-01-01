# ADR: Candidate dedicated quota API rather than best-effort hints

Status: proposed; reference contract only.

The Neutron extension driver must persist the quota in authoritative state
and project it on standard OVN lifecycle paths. Port hints can be ignored and
are therefore unsuitable for a mandatory hard bound. A conditional,
single-port API operation can prevent stale client changes; it does not itself
guarantee controller or packet admission convergence, budget atomicity or
authentication. See [the candidate contract](../neutron-quota-contract.md)
for testable interfaces and the required real Neutron integration. No
production write mode or raw NB fallback is enabled by this ADR.
