# Read-only accounting

Run on a disposable Linux OVS host: `go run ./cmd/octoguard -datapath system@ovs-system`.

The CLI reads zone limits and reported counts via ovs-appctl, with a five-second timeout. It does not change limits. The parser is based on the output example in https://mail.openvswitch.org/pipermail/ovs-dev/2020-December/378496.html and the command contract at https://www.openvswitch.org/support/dist-docs/ovs-dpctl.8.html.

Reported zone counts are not proven equivalent to all kernel conntrack allocations. Missing zones must not be interpreted as zero usage. Compare against conntrack dumps and nf_conntrack_count in the lab before using these observations for enforcement. Output compatibility across OVS versions remains unverified.
