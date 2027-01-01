# Fixed-operation lab writer boundary

The restricted principal is a dedicated local service account with no general
sudo access or readable Keystone token. Direct OVSDB access must be evaluated
for every transport; denying the Unix socket alone is insufficient.
It may request exactly one zero-argument root helper invocation. The helper
uses a root-owned enrolled policy, endpoint, token, binary, private audit
log, explicit disposable-lab marker and a persistent 60-second attempt
limit. It does not accept caller flags/environment or expose plan output.
The existing native CAS, occupancy, ownership, local convergence and journal
guards remain in the trusted OctoGuard CLI.

The DevStack test installs this boundary only on a disposable GitHub-hosted
runner; it tests direct NB socket denial, arbitrary sudo denial, one real
quota change, rate-limit denial and post-apply convergence. This is stronger
local caller containment, **not** database-level least-privilege RBAC.
The trusted root helper still has broad local socket privileges; its lab token
is admin in CI. It is not approved for production use. A production writer
must use a narrowly scoped service identity and a control-plane integration
that enforces authorized port/field mutation server-side, with audited
recovery. The lab marker is not evidence of actual isolation on an arbitrary
machine; do not deploy this helper on production.

The broker and its child no longer depend on the hosted runner's general
/usr/local/bin directory. Enrollment copies the exact lab binaries into
a root-private executable directory and the child uses only that PATH and
a fixed working directory. The helper path is /usr/libexec; trusted
directory permissions are checked without weakening the original gate.
Failures return a fixed phase name and root-only diagnostics; only
static audit events may be uploaded. This is not protection against a
compromised root, build runner, or system dynamic loader.

## Network-transport containment (lab only)

The passing DevStack run 53023316830 configured plaintext NB/SB listeners
on 6641/6642 (0.0.0.0). Its Unix denial did not prove denial of those TCP
listeners. The follow-up test inventories the exact known lab listeners,
rejects unexpected configuration (including TLS), checks NB and SB Unix
socket denial, proves raw TCP reachability before containment using read-only
list-dbs, and blocks outbound IPv4/IPv6 for the dedicated trigger UID only.
It then retests denied TCP access and positive root access and runs the
fixed helper again. Rules remain until disposable runner destruction.
This is a local account network filter, not server-side RBAC, TLS identity,
a protection against a local proxy, or a supported production deployment.
The new checks require a new observed passing run.

The exact inventory validator accounts for the observed SB output
`read-write role="" ptcp:6642:0.0.0.0` without accepting other roles,
modes or additional listeners. Unit fixtures cover annotated/plain output
and fail-closed rejection of unexpected inventory. This does not grant
or verify server-side RBAC.
