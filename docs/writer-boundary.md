# Fixed-operation lab writer boundary

The restricted principal is a dedicated local service account with no direct
OVSDB permissions, no general sudo access and no readable Keystone token.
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
