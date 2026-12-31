# Initial measured results

Source: [GitHub Actions run 52770115721](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/52770115721),
commit `e4962811cd85c4dd0f6a3ab964ce7bfd9c28284f`.
Both jobs passed; see the linked run and its raw artifacts.

## Standalone OVS admission experiment

Ubuntu hosted VM; kernel 7.0.0-1020-azure; OVS 3.3.9, DB schema 8.5.1.
One paired trial, four zones, three tenants. Alpha's fixed budget is 40 entries.
Before measurement both alpha zones contain 18 and 2 entries, respectively.

| Metric | Static Native OVS | Adaptive OctoGuard |
| --- | ---: | ---: |
| Alpha hot zone limit | 20 | 28 |
| Alpha cool zone limit | 20 | 12 |
| Alpha aggregate limit | 40 | 40 |
| New hot-zone UDP exchanges | 2/10 | 10/10 |
| Healthy tenant beta | 4/4 | 4/4 |
| Healthy tenant gamma | 4/4 | 4/4 |

Raw [OVS output artifact](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/52770115721/artifacts/18249347098).

This tests utilization under skewed zone demand, not global table exhaustion
or production traffic. The small sample is illustrative and cannot establish
a population-wide performance advantage.

## Allocator microbenchmark

100 tenants, 1,000 zones, Go 1.22.12 on Intel Xeon 6975P-C (4 logical CPUs).
Observed 6,560 iterations, 171,398 ns/op, 135,122 B/op, 883 allocations/op.
This measures planning only, not OVS operations or packet throughput.
[Raw benchmark artifact](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/52770115721/artifacts/18248203357).

## Production-hardening lab evidence (2026-12-31)

- [Run 52929850834](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/52929850834):
  ten paired OVS admission trials, static 20/100, adaptive 100/100; all 20
  established TCP checks passed (one per scenario). A real acknowledged OVS
  write was followed by SIGKILL, then recovery restored all baseline limits.
  An unresolved pending transaction blocked another apply. An OVN marker
  blocked standalone writes. Both Go test matrices passed (1.27.5 and 1.26.12
  as logged by the runner).
- [OVN discovery job 163870754853](https://github.com/AboalfazlForooghi2004/OctoGuard/actions/runs/52930164623/job/163870754853):
  OVN 24.03.8, observed local allocations `og-lsp=1`, `og-switch_snat=2`,
  `og-switch_dnat=3`. All were inherited, limit 0, count 0. No OVS zone limit
  changed. Standalone preflight refused the active OVN configuration.

These are bounded CI lab results, not a production soak, NAT traffic test,
migration test, or definitive global saturation/isolation benchmark.
