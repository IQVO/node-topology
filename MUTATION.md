# Mutation testing: residual mutants

Measured with gremlins v0.6.0, one worker, one `gremlins unleash ./internal/domain/<pkg>` per package
(`make mutation`, the same loop as the `mutation-fast` CI job). Efficacy is 100.00% in every package.

## NOT COVERED by the cover profile, killed in fact (not equivalent)

| Package | File:line | Mutators | Why it is reported NOT COVERED |
| --- | --- | --- | --- |
| servicearea | `carriers.go:99` (`o.CostPerPackageCents < 0 \|\| o.CostPerPackageCents > MaxCarrierCostCents`) | CONDITIONALS_BOUNDARY, CONDITIONALS_NEGATION on both operators (4) | `case` expression of a tagless `switch` |
| servicearea | `carriers.go:102` (`o.TransitMinutes < 1 \|\| o.TransitMinutes > shared.MaxInt32`) | CONDITIONALS_BOUNDARY, CONDITIONALS_NEGATION on both operators (4) | same |

Go's cover tool instruments the body of each `case` clause and never the `case` expression itself, so
gremlins sees no covered block on those two lines (HARNESS.md "tagless switch" pitfall). The tests
execute and assert both lines: `TestCarrierOptionListShape`, `TestRestoreRejectsCorruptCarrierRows`
and `TestCarrierOptionAcceptsTheLowerBounds` fail under each of the 8 mutations. Verified by applying
each mutation by hand and running `go test ./internal/domain/servicearea` (all 8 fail).

Their cost is on the mutator-coverage figure only: servicearea measures 87.30%, so
`.gremlins.yaml` carries `mutant-coverage: 87`. Rewriting that `switch` as an `if` chain (production,
behaviour-preserving) moves both lines into covered blocks and lets the gate rise to 99.

## Equivalent mutants

None.

## Mutation on every PR (wave 2: model-based tests)

The `mutation-fast` CI job and `make mutation` already loop every domain package
(`for pkg in ./internal/domain/*/` / `MUTATION_FAST_PKG := ./internal/domain/*/`, one `gremlins unleash` each,
`|| exit 1`, timeout 30 min), so every class-A package (node, lane, servicearea; see PBT.md "Model-based
coverage") and the class-B packages region and shared are mutated on every PR. ci.yml, the Makefile and
`.gremlins.yaml` are unchanged (thresholds stay plain numbers, `efficacy: 99`, `mutant-coverage: 87`); HARNESS.md's
sensor row, which still said "one aggregate, ~1 min", now names the loop (~4 min on develop's last run).

Measured locally with gremlins v0.6.0, the repo's `.gremlins.yaml`, a private GOCACHE and `go clean -testcache`
first, one `gremlins unleash ./internal/domain/<pkg>` per package (killed / lived / not covered, efficacy, mutator
coverage), before = origin/develop, after = this branch:

| Package | Before | After | Gate (99 / 87) |
| --- | --- | --- | --- |
| lane | 44 / 0 / 0, 100.00%, 100.00% | 44 / 0 / 0, 100.00%, 100.00% | pass |
| node | 262 / 0 / 0, 100.00%, 100.00% | 262 / 0 / 0, 100.00%, 100.00% | pass |
| region | 21 / 0 / 0, 100.00%, 100.00% | 21 / 0 / 0, 100.00%, 100.00% | pass |
| servicearea | 55 / 0 / 8, 100.00%, 87.30% | 55 / 0 / 8, 100.00%, 87.30% | pass |
| shared | 31 / 0 / 0, 100.00%, 100.00% | 31 / 0 / 0, 100.00%, 100.00% | pass |

The score was already at its ceiling, so the model-based tests do not move it: they add what gremlins' operator
mutants cannot express (rule order, event payloads, UTC normalisation, aliasing, use-case publishing), proven by the
27 hand mutations listed in PBT.md "Findings". servicearea's 8 NOT COVERED mutants are the tagless-switch artefact
above, unchanged (the rewrite is production code, out of scope here).
