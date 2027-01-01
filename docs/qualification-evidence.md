# Qualification evidence (branch-level, 2026-12-31)

This is an evidence index, not a release certification. Integration branch
runs must be verified independently; no production writes are authorized.

| Gate | Exact test evidence | Qualification boundary |
|---|---|---|
| Native Neutron/OVN apply, RBAC, restart, SNAT/FIP | [53004283615](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/53004283615) | Disposable DevStack with experimental Neutron overlay |
| Nova live migration | [53009102890](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/53009102890) | Two registered computes, nested independent guest, destination zone 9 limit 30 |
| OVSDB RAFT leader/quorum loss | [52989579309](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/52989579309) | Three OVSDB processes on one runner; no independent fault domains |
| Global saturation and extended soak | [53005208447](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/53005208447) | Nested guest deliberately limited to 256 entries; standalone synthetic OVS traffic |
| Security CI | [53005099395](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/53005099395) | Eight jobs, direct TLS client and response bound; not least-privilege NB write authority |

Measured pressure: 256/256 kernel entries reached, 241/320 real TCP
admissions, write and journal refusal, established TCP preserved, original
max restored (65536) and post-pressure apply verified.

Measured soak: 1800.754 seconds, 2305 rounds, 18440/18440 healthy
admissions, 16520/23050 hot admissions (6530 rejected), 2305 established
TCP continuity checks, peak observed kernel count 1255. This is a bounded
synthetic lab, not a production performance guarantee.

Still required: integrated CI, supported Neutron lifecycle integration,
least-privilege native write control plane, independent fault-domain HA,
representative staging traffic and operator-authorized canary. See
[production-readiness.md](production-readiness.md) and
[staging-qualification.md](staging-qualification.md).

## Integrated qualification rerun: 97e2fb48c65d89fbf39d6ea73d3f620415b4031f

All six push workflows succeeded: [CI](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/53016398398),
[CI](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/53016548692),
[DevStack](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/53016398515),
[real migration](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/53016398362),
[RAFT](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/53016398360),
[pressure/soak](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/53016398423).
Job logs confirm migration destination zone 8, limit 30; recovered RAFT
limits [40, 40]; actual global count 256/256 with 241/320 admissions.
Soak elapsed 1801.120 seconds: 2305 rounds, 18440/18440 healthy and
16520/23050 hot admissions, 2305 established TCP checks, peak kernel
count 1771. These are new measured results for the integrated commit.

## Writer qualification rerun: 24803fbd24b565d7b1942942bacbb54629243451

[CI](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/53017200090) passed all eight
jobs. [DevStack](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/53017200124)
failed: raw NB connection was explicitly denied, but the permitted helper
invocation returned a generic failure. NAT job step passed. The exact
helper failure cause was not recorded because diagnostics were suppressed.
The next revision isolates the binaries and exposes static failure stages
while retaining private diagnostics; it requires a new successful run.

Production blockers are unchanged: supported Neutron ownership of a
persistent quota across lifecycle operations, server-side scoped write
authority, independent failure-domain HA, and owner-authorized staging
canary. Do not merge unqualified native enforcement or certify production.

## Writer rerun: 37c16a44ca4aaa0d4f76c06032c5635a193a9e1f

[CI 53023316854](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/53023316854)
passed 8/8. [DevStack 53023316830](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/53023316830)
passed all steps. Actual job 164181604030 reports REAL_FIXED_WRITER_ALLOWED,
REAL_RAW_NB_DENIED, REAL_WRITER_RATE_LIMITED, native apply, cross-project
token denial, controller restart and all three NAT markers. Artifact
18354487440 was downloaded and inspected; writer-boundary-audit.txt records
2026-12-31T19:28:50Z enrolled-lab-apply start and exit=0; static result
and NAT files agree with the job log.

Important limitation: DevStack log configures ptcp:6641:0.0.0.0 and
ptcp:6642:0.0.0.0; Unix socket denial does not establish TCP/TLS denial.
The previous run did not probe those transports. The new lab test adds
read-only TCP positive controls, a UID-scoped network filter, negative
probes, and root positive controls. Results are pending until CI runs.
No production gate closed; no server-side authorization claim.

## Transport qualification: 5d403d388786a1c40c5b7c36d4221da0e6c3ad19

[CI 53098084032](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/53098084032)
passed 8/8. [DevStack 53098084000](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/53098084000)
failed at the listener inventory assertion, before the TCP probes or UID
filter. Actual job 164424528021 and downloaded artifact 18385931069 agree:
NB=ptcp:6641:0.0.0.0; SB=read-write role="" ptcp:6642:0.0.0.0.
NB Unix denied and all three NAT markers succeeded. No TCP test or new
writer success claimed. The SB output includes mode and role; strict
validator now accepts exactly the known annotated or plain representation,
rejects extra listeners, TLS, other roles/modes, or different addresses.
Local fixture test and new CI step added; DevStack rerun required.

## Transport rerun: 30d68ab2603a57d409a55ee7570a793071c55c54

[CI 53100053433](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/53100053433)
passed 8/8; [DevStack 53100053445](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/53100053445)
passed all steps. Job 164430806041 and downloaded artifact 18386710653
confirm: NB/SB Unix permission denial; unauthenticated TCP list-dbs before
filter for both ports; both refused after UID-scoped filter; root TCP
positive control; fixed writer audit start and exit=0 at 2027-01-01T06:34:28Z;
rate-limit denial; native apply, foreign project denial, controller restart;
FIP DNAT, FIP source NAT, router SNAT. This is a real disposable lab, not
remote server-side RBAC or production staging. No production gate waived.
