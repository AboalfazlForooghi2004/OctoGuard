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
