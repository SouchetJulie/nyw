# Roadmap

## Milestones

| Milestone | Content                                                                                              | Done when                                  |
| --------- | ---------------------------------------------------------------------------------------------------- | ------------------------------------------ |
| M1        | CLI `review`: R only, JSON, budgets, logging, pricing, blast radius (decision 14), Anthropic adapter | orchestrator tests green                   |
| M2        | Critic + inner loop + reflection + ledger + `critic_strategy` + OpenAI-compatible adapter            | convergence observed on 5 PRs              |
| M3        | Internal eval set + B0/B1/AR-same/AR-diff + context variants                                         | first `EVAL.md` with cost plot             |
| M4        | Choice of the fixer agent, fixer protocol + verification (worktree, scope, tests, bisect)            | zero unflagged regressions on internal set |
| M5        | GitHub Action (review-only) + dogfooding                                                             | the tool reviews its own PRs               |
| M6        | MCR/SWR-Bench subset, `auto` strategy evaluated, demo README                                         | results published                          |

After M3, only if measurements justify it: `golang.org/x/tools` call graph for Go, and PR/issue intent as extra input (untrusted text, see [security model](architecture.md#security-model)).

## Open questions

1. **Blast-radius ranking**: which token cap, and how to push down names with many usages? The parser is chosen (decision 22); in its test, skipping symbols with more than 500 kept hits raised precision from 0.11 to 0.27 for a recall of 0.98 ([results](../experiments/blast-radius/RESULTS.md#where-the-noise-comes-from)).
2. **Pre-check commands** ([overview](architecture.md#overview)): `nyw` picks no linter; the reviewed repository declares its own lint, typecheck and test commands. To settle when pre-checks are tackled:
   - Need: redundant in CI, where lint and test jobs can run before `nyw`; of little use locally. The fixer verification (M4) needs these commands anyway.
   - Key shape: a `pre_checks` list (name, command, timeout per entry) or fixed `lint` / `typecheck` / `test` keys.
   - Default: no command when none is configured, without auto-detection, which could run the wrong one.
   - Mandatory timeout, and working directory (root of the reviewed version).
   - Security: these commands run code. Decision 18 already reads the configuration from the base branch in CI, so a PR cannot change them; this must be stated for them explicitly.
   - The "cheap fix" after a failure belongs to the fixer (M4); M1 only stops.

Deferred until measured: large-diff thresholds and splitting (decision 12).
