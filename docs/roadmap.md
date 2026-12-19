# Roadmap

## Milestones

| Milestone | Content | Done when |
|---|---|---|
| M1 | CLI `review`: R only, JSON, budgets, logging, pricing, blast radius (decision 14), Anthropic adapter | orchestrator tests green |
| M2 | Critic + inner loop + reflection + ledger + `critic_strategy` + OpenAI-compatible adapter | convergence observed on 5 PRs |
| M3 | Internal eval set + B0/B1/AR-same/AR-diff + context variants | first `EVAL.md` with cost plot |
| M4 | Choice of the fixer agent, fixer protocol + verification (worktree, scope, tests, bisect) | zero unflagged regressions on internal set |
| M5 | GitHub Action (review-only) + dogfooding | the tool reviews its own PRs |
| M6 | MCR/SWR-Bench subset, `auto` strategy evaluated, demo README | results published |

After M3, only if measurements justify it: `golang.org/x/tools` call graph for Go, and PR/issue intent as extra input (untrusted text, see [security model](architecture.md#security-model)).

## Open questions

1. **Blast-radius details**: which pure-Go parser (candidates: `gotreesitter`, `transit`), to be tested against plain `git grep` on real Go, Python and TypeScript repos? Which token cap?

Deferred until measured: large-diff thresholds and splitting (decision 12).
