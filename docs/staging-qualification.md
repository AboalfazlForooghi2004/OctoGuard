# Independent staging and privilege qualification

This procedure is **read-only**. Neither a nested guest nor GitHub-hosted
CI proves independent-host fault tolerance, and no staging cloud credentials
or operational approval are available through CI.

## Observer boundary

Create a local account named `octoguard-observer` with no OVSDB group
membership and no other sudo permissions. Install the reviewed OctoGuard
binary as root-owned, non-group/world-writable `/usr/local/bin/octoguard`.
Install `deploy/observer/octoguard-observe` root-owned mode 0755 in
`/usr/local/libexec`, all parent directories root-owned and non-writable by
the observer. Verify its digest against the exact reviewed build. Install
the sudoers fragment with mode 0440 using `visudo -cf`; never grant
`ovs-appctl`, `ovsdb-client`, shell or arbitrary OctoGuard arguments.
The helper strips the caller's environment and provides no parameters or
Keystone credentials. The helper remains trusted root code with local socket
access; this is command-level containment, not a least-privilege OVN writer.

Validate on staging before using it: the observer may invoke the exact
zero-argument helper, but sudo must reject the same helper with an argument,
direct OctoGuard invocation, ovs-appctl and a shell. Inspect existing sudo
groups and ACLs; this fragment cannot revoke other permissions.

## Read-only canary

On the approved staging chassis run the repository's
`lab/staging/read-only-canary.sh` as the observer with
`OCTOGUARD_APPROVED_STAGING=1` and a new private output directory.
Default is 1441 samples one minute apart (at least 24 hours from first to last). Retain observations and system
version/topology evidence privately; don't publish tenant identifiers.
This measures accounting availability, not quota enforcement. Review sample
completeness, API error budget, workload SLOs and external manager drift.
No automatic transition to write mode exists.

After collection, run `python3 -I lab/staging/verify-canary.py PRIVATE_OUTPUT_DIR`.
The offline verifier requires a complete 24-hour series, private regular files,
strict JSON envelopes, stable backend, and bounded inter-sample gaps. It emits
only metadata and a SHA-256 evidence digest; it explicitly sets
`production_authorized=false`. A short smoke run can collect samples but will
not pass this verifier. Retain the raw evidence privately. The digest detects
subsequent content changes when compared with a trusted record, not fabricated
observations or a compromised operator; independent topology, logs, owner
approval, actual workload SLOs and server-side authorization remain required.

## Remaining production release gates

- Three independent NB/SB controller hosts and two or more independent Nova
  compute hosts (separate kernels and failure domains); test leader loss,
  quorum loss, host reboot, migration and rollback with real client traffic.
- Defined Neutron release and supported ownership mechanism for native
  quota options. The disposable CI overlay is an experimental change to
  Neutron, not an upstream-approved driver. Do not install it on production.
- Explicit Keystone service identity with only required read permissions to
  enrolled ports; prove cross-project denial and binding metadata availability
  against the actual Neutron policy. No general cloud admin token.
- Restrict the native mutation principal to an audited, server-side operation
  on enrolled UUIDs and the CT limit key; raw unrestricted NB credentials are
  not least privilege. This broker/RBAC integration is not implemented.
- Agree with the infrastructure owner on initial quotas, aggregate capacity
  and reserve, NAT/TCP continuity and workload SLOs, incident thresholds,
  rollback responsibility and change window.
- Run read-only staging for an agreed window (at least 24 hours recommended),
  then a separately authorized bounded write canary only after every gate
  has passed. Abort on any ownership/placement drift, unexpected quota
  change, failed mutation, unexplained admission regression or SLO breach.
  Do not bypass the currently explicit lab-only write restriction.

No claim of production readiness is justified by completion of this
document or by a successful read-only sample collection.
