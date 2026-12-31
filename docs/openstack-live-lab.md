# Real OpenStack laboratory (experimental)

The separate `Real OpenStack lab` GitHub workflow provisions DevStack
(stable/2026.2) on a fresh Ubuntu 24.04 hosted VM with source-built OVN 26.03.0/OVS 3.7.1 and QEMU. Ubuntu 26.04 attempts failed in OS package dependency resolution before OpenStack started.
This is intentionally not part of the small fast CI gate. It runs actual
Keystone, Neutron ML2/OVN, Nova, Glance and the OVN controller. Credentials are
ephemeral; no production endpoint or credentials are required. The runner is
disposable; do not execute the installer on an existing infrastructure node.

The smoke test creates a network/subnet, two ports, and two real Nova guests.
It obtains a scoped Keystone token, uses the Neutron service catalog API,
provisions positive native baseline limits, and checks that OctoGuard's
planning and native update converge on the corresponding local OVS zones.
It also rejects an invalid token and wrong project claim, and verifies that
an unrelated NB option survives. The job reports artifacts and fails closed
if any prerequisite or assertion fails; a successful job is not assumed.

This is single-chassis acceptance only. A passing run does not qualify
migration, multi-chassis HA, NAT, sustained pressure, concurrent CMS writers
or production SLOs. See [production gates](production-readiness.md).
