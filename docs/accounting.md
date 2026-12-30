# Accounting

`octoguard -mode inspect` lists explicit zone overrides, not every used zone.
The unfiltered output format and inherited-zone query behavior are verified
against OVS v3.3.0 upstream system tests. For explicit query use
`ovs-appctl dpctl/ct-get-limits system@ovs-system zone=101,102`.
The parser rejects unexpected formats. Counts may differ from actual kernel
allocations; no missing zone is treated as zero occupancy. Apply requires
pre-existing explicit positive limits with exclusive ownership. See ADR 0001.
