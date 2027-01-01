# Proposed Neutron-owned quota extension contract

**Status: prototype contract only.** This branch does not install a Neutron
extension, change a real database, provide a Keystone policy, or activate a
new writer CLI. The existing native NB lab writer remains experimental.

## Why this contract

At Neutron commit [0387fea06](https://github.com/openstack/neutron/blob/0387fea06a9253347671df7f0208edcd45a48ff7/neutron/plugins/ml2/drivers/ovn/mech_driver/ovsdb/ovn_client.py),
`OVNClient._get_port_options` computes fresh LSP options used by create and
update, rather than using existing NB state as the authority. Normal
Neutron changes can therefore erase an externally owned option. The old
lab preserve-current-NB overlay does not solve replay or rebuild.

The [port-hints spec](https://specs.openstack.org/openstack/neutron-specs/specs/2023.1/ovs-tx-steering.html)
explicitly permits hints to be ignored; do not use that interface for a hard
quota. The [ML2 extension driver API](https://docs.openstack.org/neutron-lib/2025.1/reference/modules/neutron_lib.plugins.ml2.api.html)
provides persistence hooks and port dictionary extension. The
[Networking API revision extension](https://docs.openstack.org/api-ref/network/v2/)
supports conditional changes via If-Match and 412 on a stale revision.

## Proposed API (not an existing upstream extension)

- Discovery: `octoguard-ovn-ct-quota`, `standard-attr-revisions`,
  `revision-if-match`; absent alias blocks the candidate client.
- Dedicated port attribute `ovn_ct_zone_limit`: null means unenrolled;
  positive uint32 means explicitly enrolled. The client cannot enroll or
  clear a quota. Provisioning/offboarding require a separate operator workflow.
- Scope: a principal from authenticated Keystone middleware mapped to a
  server-owned enrollment record for one port UUID/project and max limit;
  reject arbitrary field changes, foreign ports, stale revision, migration/
  unstable compute VIF, missing baseline, zero/null and out-of-bound quota.
- Conditional single-port PUT with only the quota field and
  `If-Match: "revision_number=7"`. No raw NB fallback or retry on failure.
- A successful API response must be read back with matching new revision and
  target. A transport error or unexpected result is indeterminate; operator
  reconciliation is required. HTTP success is not NB/SB/datapath convergence.
- A single-port maximum is not an atomic tenant-wide quota or reservation;
  global occupancy, concurrency, journal, and rollback require integration.

## Reference implementation in this branch

`integrations/neutron/quota_projection.py` implements pure authorization
and rendering contracts; it uses no DB, network, or shell. Identity must
already have been authenticated. It renders authoritative data into
`ct-zone-limit` during create/update/rebuild/migration and rejects missing
attribute, competing owner or unsupported enrolled port. The test cases are
synthetic contracts, not a real migration or Neutron policy test.

`internal/neutron/quota_contract.go` provides an internal, unexported,
disconnected candidate API client; unit tests use a loopback HTTP fixture.
The existing TLS/no-proxy/no-redirect transport and bounded body are reused.
No CLI exposes these operations. No production write authorization is granted.

## Required actual Neutron implementation

1. Submit dedicated extension design for review; define API schema/validators,
   migration for durable per-port quota and enrollment records (FK/cascade,
   quota range constraints), versioned object and port revision integration.
2. Implement ML2 extension driver and precommit validation, with explicit
   Keystone policy plus server-side enrollment check **inside the same
   transaction** as the revision constraint and persistence. API body must
   be quota-only for the scoped service identity. Do not grant generic admin.
3. Render persisted data in OVNClient's common option construction for
   create/update and synchronization paths; do not read existing NB value
   as authority. Ensure unsupported ports or absent extension fail closed.
   A stale event must not overwrite a newer revision. Never clear an
   enrolled quota via ordinary updates. Establish explicit drained offboarding.
4. Compare exact port revision and NB/SB/chassis state and recover from
   interrupted postcommit, without transient unlimited values for enrolled
   ports. Evaluate disabled or blocked admission if authoritative enforcement
   cannot converge. Do not use direct SQL or the disposable overlay in production.
5. Verify actual Neutron integration on pinned versions: API validation and
   Keystone policy (foreign port/project/other fields), ordinary update,
   deletion/recreation, database repair/replay, Nova migration, controller
   restart, simultaneous revision conflicts, interrupted postcommit and
   rollback, with real traffic. Then test independent failure domains and
   owner-authorized staging. These are open release gates, not completed tests.

The first real lab used Neutron revision 0387fea06 and DevStack e66e72e0;
these are evidence of the previous overlay lab only, not compatibility
declarations for this proposed extension.
