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
