# OctoGuard

**Fair connections. Resilient clouds.**

Experimental tenant-aware conntrack budget planner for standalone Linux OVS.
Experimental read-only local OVN zone discovery and lab-only native NB writes are available; production writes are unsupported.

## Scope

OctoGuard groups explicitly owned zones into fixed tenant budgets and plans
static or occupancy-aware limits. Adaptive mode shares residual capacity inside
a tenant, never borrows another tenant's budget. No active connection eviction.

## Quick start (disposable VM only)

Requires Go 1.22+, Linux kernel OVS conntrack limit support and ovs-appctl.
Provision the four example zones with nonzero explicit limits before workloads,
using the lab script. No OVN or other limit manager may own this datapath.

```sh
go build -o octoguard ./cmd/octoguard
./octoguard -mode capabilities
./octoguard -mode auto-inspect
./octoguard -mode inspect
# On an OVN chassis, read-only opaque allocation keys (not tenant IDs):
./octoguard -mode ovn-inspect
./octoguard -mode plan -config configs/example.json -adaptive
./octoguard -mode shadow -config configs/example.json -adaptive -samples 10 -interval 5s
sudo install -d -m 0700 /var/lib/octoguard-lab
sudo ./octoguard -mode preflight
sudo ./octoguard -mode apply -config configs/example.json -adaptive -allow-lab-write -journal /var/lib/octoguard-lab/transaction.json
```

Plan and shadow never write; shadow emits bounded JSON-line observations for a pilot. Apply requires explicit lab acknowledgement and the fixed host-wide journal
file in a private directory. It checks all explicit limits, known OVSDB
ownership markers and kernel headroom, applies decreases first, verifies writes,
and attempts guarded rollback on errors. Use `-mode recover` with the same
journal and explicit lab acknowledgement after an interruption. New apply operations are blocked until a pending operation is resolved. Terminal journals are archived. Recovery refuses drift,
terminal journals and unsafe occupancy. See the [production readiness gates
and recovery runbook](docs/production-readiness.md).

No guarantee of isolation against unconfirmed allocation pressure, oversubscription,
concurrent external writers, or host/process crashes. The policy's capacity and
reserve are operator assumptions, not measured kernel capacity.

## Development

```sh
go fmt ./...
go vet ./...
go test -race ./...
go test -bench=. -benchmem ./internal/allocator
```

See [research](docs/research.md), [design decision](docs/adr/0001-single-host.md)
and [lab](lab/README.md). Apache-2.0. Research MVP; not production-ready.

## Initial evidence

[Measured OVS experiment and allocator benchmark](docs/results.md).
A bounded single-host lab observed improved hot-zone admission with the same
fixed aggregate tenant budget; this is not a global exhaustion or production
reliability claim.

See [runtime compatibility and version matrix](docs/compatibility.md) for capability-based backend selection and qualification boundaries.

Experimental [Neutron / native OVN writer](docs/ovn-writer.md): explicitly
enrolled, single-chassis compute VIFs only, native Northbound conditional
transactions, durable recovery, and lab acknowledgement. Real DevStack and nested compute qualification have passed on feature branches with an experimental Neutron persistence overlay. No production write authorization. See [qualification evidence](docs/qualification-evidence.md) and [staging gates](docs/staging-qualification.md).
