# Disposable standalone OVS lab

Run ONLY on a disposable VM with no production interfaces, OVN, or other
conntrack limit owners. Ubuntu 24.04 with kernel OVS and conntrack limit support,
Go 1.22+, Python 3, iproute2 and openvswitch-switch are required.

```sh
sudo apt-get install openvswitch-switch iproute2 python3
go build -o octoguard ./cmd/octoguard
sudo env OCTOGUARD_DISPOSABLE_VM=1 python3 lab/experiment.py ./octoguard
```

Each of ten paired trials creates four isolated point-to-point OVS bridges, grouped into
three tenants (two zones for alpha). UDP echo exchanges warm both alpha zones
with skewed occupancy. Compare static limits with an adaptive reconciliation
on separate zone IDs; check new exchange success on the hot zone and both
healthy tenants. It sends bounded traffic (tens of datagrams), does not modify
global conntrack sysctls, does not flush conntrack, and removes only its own
bridges, namespaces and explicit overrides. It refuses to run if any explicit
limits already exist. The journal and raw JSON observations are printed.

This demonstrates local zone admission/utilization, not saturation of the
global kernel table, TCP session survival, or a full OpenStack benchmark.
The ten trials use distinct zone IDs but share one disposable VM; repeat in fresh VMs for broader evidence. Use results only if the
assertions pass. GitHub CI runs this as a separate privileged disposable-runner
job if the hosted runner supports OVS. A runner lacking kernel support is a
real validation failure, not a passing test.
