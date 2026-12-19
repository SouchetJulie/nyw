# Roadmap

## Milestones

| Milestone | Content | Done when |
|---|---|---|
| M1 | CLI `review`: R only, JSON, budgets, logging, pricing, blast radius (decision 14) | orchestrator tests green |
| M2 | Critic + inner loop + reflection + ledger + `critic_strategy` | convergence observed on 5 PRs |
| M3 | Internal eval set + B0/B1/AR-same/AR-diff + context variants | first `EVAL.md` with cost plot |
| M4 | Fixer protocol + verification (worktree, scope, tests, bisect) | zero unflagged regressions on internal set |
| M5 | GitHub Action (review-only) + dogfooding | the tool reviews its own PRs |
| M6 | MCR/SWR-Bench subset, `auto` strategy evaluated, demo README | results published |

After M3, only if measurements justify it: `golang.org/x/tools` call graph for Go, and PR/issue intent as extra input (untrusted text, see [security model](architecture.md#security-model)).

## Open questions

1. **Blast-radius details**: which pure-Go parser (candidates: `gotreesitter`, `transit`), to be tested against plain `git grep` on real Go, Python and TypeScript repos? Which token cap?
2. **Non-escalated `DISAGREE_CONCERN`** (lower severity, or escalation off): drop, or list in the report?
3. **LLM provider(s)** for v1 ([non-goals](architecture.md#non-goals)).

Deferred until measured: large-diff thresholds and splitting (decision 12).
