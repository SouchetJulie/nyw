# Architecture

> Status: design, not implemented yet. Sections marked **[TBD]** are open, see the [roadmap](roadmap.md#open-questions).
> Message formats are in [protocol.md](protocol.md), settings and budgets in [configuration.md](configuration.md), decisions in [DECISIONS.md](../DECISIONS.md).

## Context and motivation

Current LLM reviewers (PR-Agent, Claude Code Action, Pullfrog…) mostly do a **single review pass**. Their main known weakness is **low precision**: many false positives, which cost human time and, inside an automated loop, tokens.

Two recent works point the way:

- **Adversarial Review (AR, ICML 2026)**: a reviewer and a critic argue over a frozen artifact; disagreement must be evidence-backed. Only the converged review reaches the agent that edits the code.
- **OpenCodeReview (Alibaba, 2026)**: make everything that can be deterministic deterministic (file selection, bounded tools, iteration caps) and leave only the reasoning to the model.

This project combines both: **the AR protocol, executed by a deterministic orchestrator, with explicit budgets and a public cost/quality evaluation.**

## Goals

1. Produce **verifiable** findings: each one carries a concrete failure scenario. Findings without one are dropped before any further call.
2. **Bound cost**: no run exceeds a token/dollar budget and a round count fixed in advance.
3. **Converge**: the loop stops on its own and never re-raises what has already been handled.
4. **Measure**: publish precision, recall and cost against baselines.
5. Run **locally (CLI)** and **in CI (GitHub Action)** on the same core.
6. **Look beyond the diff**: find bugs the change causes in files it does not touch (its "blast radius").

## Non-goals

- Replacing human review. The final output is a proposal; a human merges.
- Competing with PR-Agent on platform integrations (GitLab, Bitbucket, UI…).
- Automatic fixing in CI in v1. CI is **review-only**; fixes happen locally.
- A dedicated adapter for every LLM provider. v1 has two: Anthropic and OpenAI-compatible ([providers](configuration.md#providers)).

## Overview

```
         ┌──────────────────────────────────────────────┐
         │      ORCHESTRATOR (deterministic code)       │
         │  budgets · rounds · stop · ledger · logs     │
         └──────────────────────────────────────────────┘
diff ──► [0] Pre-checks (lint, typecheck, tests) ── fail ─► stop / cheap fix
             │
             ▼
┌──────── OUTER LOOP (editing), max N_outer rounds ─────────────┐
│  ┌──── INNER LOOP (review), artifact frozen, max N_inner ───┐ │
│  │  [1] Reviewer R  → findings JSON                         │ │
│  │  [2] Critic C    → verdict per finding                   │ │
│  │      AGREE | DISAGREE_EVIDENCE | DISAGREE_CONCERN        │ │
│  │  [3] R revises on disagreement → converge or hit limit   │ │
│  └──────────────────────────────────────────────────────────┘ │
│  [4] Ledger filter (already seen / rejected)                  │
│  [5] Independent reflection (sees diff + cited excerpts,      │
│      may only DELETE findings)                                │
│  [6] Fixer F (local only) — see protocol.md                   │
│  [7] Orchestrator verifies F's work, updates ledger,          │
│      checks budget, recomputes diff                           │
└───────────────────────────────────────────────────────────────┘
             │
             ▼
       Final report (JSON + Markdown) · human escalation if budget hit
```

**Guiding principle:** the LLM never owns control flow. Only the orchestrator decides whether to continue, stop or escalate. Agents never talk to each other directly: every message goes through the orchestrator as validated JSON.

## Blast radius

Context beyond the diff (callers, dependents, related config) is a core feature, not an add-on. It is built in two deterministic steps, without any LLM call ([ADR 14](adr/0014-deterministic-blast-radius.md)):

1. **Candidates**: extract the changed symbols with a pure-Go parser (`gositter`, [decision 22](../DECISIONS.md)), find their usages by name (1 hop, ignoring comments and strings), then add files that historically change together with the modified ones (git history). Co-change is a supporting signal: useful, but noisy on its own.
2. **Selection**: rank the candidates and keep a few short excerpts under a dedicated token cap. Each excerpt carries its origin (`call`, `same_class`, `history`).

R then does the triage as part of its normal review: there is no extra LLM call. The selection is never exhaustive, and the report must say so. If the git history is too shallow (typical in CI), the co-change signal is skipped and the report mentions it.

## Roles

| Role             | Sees                                                                                   | Tools                                                  | Can write?                                     |
| ---------------- | -------------------------------------------------------------------------------------- | ------------------------------------------------------ | ---------------------------------------------- |
| **Reviewer (R)** | diff + blast-radius context + ledger                                                   | bounded read (`file_read`, `code_search`, `read_diff`) | no                                             |
| **Critic (C)**   | diff + R's review; `test_waiver`s filed by F ([rules](protocol.md#verification-rules)) | bounded read                                           | no                                             |
| **Reflection**   | diff + consolidated findings + excerpts they cite                                      | none                                                   | no (delete only)                               |
| **Fixer (F)**    | validated findings + repo (isolated worktree)                                          | read, write inside worktree, run tests                 | yes — worktree only, no network, no `git push` |

- R and C each start from a **fresh context**. C sees R's output, never R's internal reasoning.
- R and C run on **different models by default**, configurable per role. See [configuration](configuration.md#models).

### Evidence for the reflection pass

Shown the diff only, reflection would delete valid findings located outside it. So (decision 15):

- Every finding **must cite its evidence** as `file:lines`.
- The orchestrator reads those lines itself and attaches them; it never relays R's own quotation. A finding whose citation does not exist is dropped before the call, at no LLM cost.
- Reflection still does not see the debate between R and C, so it stays independent.
- Every deletion is logged with its reason.

## Cost control techniques

- **Free pre-checks** first: don't pay an LLM for what a linter finds.
- **Path filtering**: docs, lockfiles, generated files and binaries excluded (glob rules, first match wins).
- **Prompt caching**: stable prefix (instructions + repo conventions), diff at the end.
- **Short structured outputs** (JSON), no prose.
- **Per-role models** ([configuration](configuration.md#models)), with a cheap model for reflection.
- **Per-file parallelism** for R when the diff touches independent modules.

## Security model

- **Observed content is data.** The diff, code comments and PR descriptions may contain prompt injections. They are delimited in prompts, and read-only roles cannot execute anything.
- **Isolated fixer**: dedicated `git worktree`, no network, no `push`, tool allow-list, path allow-list checked by the orchestrator ([rules](protocol.md#verification-rules)).
- **CI**:
  - review-only, minimal permissions (`contents: read`, `pull-requests: write`);
  - **never** expose secrets to fork code; no `pull_request_target` combined with checking out the PR head;
  - bring-your-own API key;
  - configuration read from the base branch, never from the PR ([why](configuration.md#precedence-and-validation)).
- **Hard budgets** double as protection against a malicious PR designed to burn tokens.

## References

- Adversarial Review: Structured Disagreement for Grounded Agentic Code Review — arXiv:2608.18167 (ICML 2026)
- OpenCodeReview: Determinism over Non-Determinism for Cost-Effective Agent-Based Code Review — arXiv:2608.09290, github.com/alibaba/open-code-review
- Ripple: From Seed to Scope: Reasoning to Identify Change Impact Sets — ICSE 2026
- PR-Agent (Apache-2.0), anthropics/claude-code-action, reviewdog
