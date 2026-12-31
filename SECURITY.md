# Security policy

OctoGuard is experimental and supports **no production write deployment** yet.
Do not grant it access to a shared or orchestrator-managed datapath.

Report suspected vulnerabilities privately to the repository maintainer
(e.g. GitHub private vulnerability reporting if enabled). Do not publish
tenant configuration, topology, credentials, or live datapath dumps in public
issues. Include a minimal disposable-lab reproduction, affected commit and
OVS/kernel version, expected behavior, and actual behavior.

The writer is privileged and assumes a trusted root operator, root-owned
private durable journal directory, and exclusive ownership of a single
kernel OVS datapath. It never intentionally flushes connections, modifies
global sysctls, or rewrites OpenFlow. Kernel limits, reads and writes are not
an atomic transaction. External actors with OVS/root access are outside the
exclusion mechanism. The fixed journal and host lock are local safety
mechanisms, not distributed coordination or authorization.

See [production release gates](docs/production-readiness.md).
