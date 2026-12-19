# DESIGN.md — `nyw` (draft v0.3)

> A cost-bounded, adversarial code review loop driven by a deterministic orchestrator.
> **nyw**: "No, you're wrong — and here is why." Pronounced /njuː/, like "new".
> Status: draft. Sections marked **[TBD]** are open. Decisions are logged in `DECISIONS.md`.

---

## 1. Context and motivation

Current LLM reviewers (PR-Agent, Claude Code Action, Pullfrog…) mostly do a **single review pass**. Their main known weakness is **low precision**: many false positives, which cost human time and, inside an automated loop, tokens.

Two recent works point the way:

- **Adversarial Review (AR, ICML 2026)**: a reviewer and a critic argue over a frozen artifact; disagreement must be evidence-backed. Only the converged review reaches the agent that edits the code.
- **OpenCodeReview (Alibaba, 2026)**: make everything that can be deterministic deterministic (file selection, bounded tools, iteration caps) and leave only the reasoning to the model.

This project combines both: **the AR protocol, executed by a deterministic orchestrator, with explicit budgets and a public cost/quality evaluation.**

## 2. Goals

1. Produce **verifiable** findings: each one carries a concrete failure scenario. Findings without one are dropped before any further call.
2. **Bound cost**: no run exceeds a token/dollar budget and a round count fixed in advance.
3. **Converge**: the loop stops on its own and never re-raises what has already been handled.
4. **Measure**: publish precision, recall and cost against baselines.
5. Run **locally (CLI)** and **in CI (GitHub Action)** on the same core.
6. **Look beyond the diff**: find bugs the change causes in files it does not touch (its "blast radius").

## 3. Non-goals

- Replacing human review. The final output is a proposal; a human merges.
- Competing with PR-Agent on platform integrations (GitLab, Bitbucket, UI…).
- Automatic fixing in CI in v1. CI is **review-only**; fixes happen locally.
- Every LLM provider on day one. **[TBD]** one or two providers behind an interface.

## 4. Overview

```
            ┌──────────────────────────────────────────────┐
            │      ORCHESTRATOR (deterministic code)       │
            │  budgets · rounds · stop · ledger · logs     │
            └──────────────────────────────────────────────┘
   diff ──► [0] Pre-checks (lint, typecheck, tests) ── fail ─► stop / cheap fix
                │
                ▼
   ┌──────── OUTER LOOP (editing), max N_outer rounds ────────────┐
   │  ┌──── INNER LOOP (review), artifact frozen, max N_inner ──┐ │
   │  │  [1] Reviewer R  → findings JSON                         │ │
   │  │  [2] Critic C    → verdict per finding                   │ │
   │  │      AGREE | DISAGREE_EVIDENCE | DISAGREE_CONCERN        │ │
   │  │  [3] R revises on disagreement → converge or hit limit   │ │
   │  └──────────────────────────────────────────────────────────┘ │
   │  [4] Ledger filter (already seen / rejected)                  │
   │  [5] Independent reflection (sees diff + cited excerpts,      │
   │      may only DELETE findings)                                │
   │  [6] Fixer F (local only) — see §7 for the contract           │
   │  [7] Orchestrator verifies F's work, updates ledger,          │
   │      checks budget, recomputes diff                           │
   └───────────────────────────────────────────────────────────────┘
                │
                ▼
          Final report (JSON + Markdown) · human escalation if budget hit
```

**Guiding principle:** the LLM never owns control flow. Only the orchestrator decides whether to continue, stop or escalate. Agents never talk to each other directly: every message goes through the orchestrator as validated JSON.

**Blast radius:** context beyond the diff (callers, dependents, related config) is a core feature, not an add-on. It is built in two deterministic steps, without any LLM call (decision 14):

1. **Candidates**: extract the changed symbols with a pure-Go parser, find their usages by name (1 hop), then add files that historically change together with the modified ones (git history). Co-change is a supporting signal: useful, but noisy on its own.
2. **Selection**: rank the candidates and keep a few short excerpts under a dedicated token cap. Each excerpt carries its origin (`call`, `same_class`, `history`).

R then does the triage as part of its normal review: there is no extra LLM call. The selection is never exhaustive, and the report must say so. If the git history is too shallow (typical in CI), the co-change signal is skipped and the report mentions it.

## 5. Roles

| Role | Sees | Tools | Can write? |
|---|---|---|---|
| **Reviewer (R)** | diff + blast-radius context + ledger | bounded read (`file_read`, `code_search`, `read_diff`) | no |
| **Critic (C)** | diff + R's review; `test_waiver`s filed by F (§7.4) | bounded read | no |
| **Reflection** | diff + consolidated findings + excerpts they cite | none | no (delete only) |
| **Fixer (F)** | validated findings + repo (isolated worktree) | read, write inside worktree, run tests | yes — worktree only, no network, no `git push` |

- R and C each start from a **fresh context**. C sees R's output, never R's internal reasoning.
- R and C run on **different models by default**, configurable per role. See §6.

### 5.1 Evidence for the reflection pass

Shown the diff only, reflection would delete valid findings located outside it. So (decision 15):

- Every finding **must cite its evidence** as `file:lines`.
- The orchestrator reads those lines itself and attaches them; it never relays R's own quotation. A finding whose citation does not exist is dropped before the call, at no LLM cost.
- Reflection still does not see the debate between R and C, so it stays independent.
- Every deletion is logged with its reason.

### 5.2 The `finding` schema

R writes as little as possible; the orchestrator fills in everything it can compute (decision 17). This saves tokens and avoids trusting a model on checkable facts.

**Written by R**

```json
{
  "title": "Report shows -1 as a real average",
  "category": "api_contract",
  "severity": "important",
  "scenario": {
    "trigger": "Render() is called with no samples",
    "expected": "\"no data\" is displayed",
    "actual": "\"Average: -1\" is displayed"
  },
  "evidence": [
    { "file": "report.go", "lines": "42-44", "side": "new" },
    { "file": "stats.go", "lines": "11-13", "side": "new" }
  ],
  "duplicate_of": null
}
```

| Key | Content | If invalid |
|---|---|---|
| `title` | One sentence: the problem, not the solution | Finding dropped |
| `category` | `logic`, `boundary`, `arithmetic`, `null`, `concurrency`, `security`, `error_handling`, `resource`, `api_contract`, `other` | Replaced by `other`, which never triggers an automatic merge |
| `severity` | `important` (wrong result, crash, vulnerability, data loss) or `minor` (limited effect) | Finding dropped |
| `scenario` | `trigger`, `expected`, `actual`, all concrete | Finding dropped if any is empty |
| `evidence[]` | Lines proving the bug; **the first one locates it**. `side: old` cites the version before the change (deleted lines) | Finding dropped if a citation does not exist, or if none is in the diff |
| `duplicate_of` | Id of a ledger finding, or `null` (§7.6) | Declaration ignored, finding kept |

Code only checks that the scenario is present; C judges its quality. Requiring evidence in the diff also drops real pre-existing bugs: accepted, because `nyw` reviews a change, not the repository. There is no confidence score (it would not be calibrated) and no suggested fix (that is F's job).

**Added by the orchestrator**

```json
{
  "id": "F3",
  "round": 1,
  "anchor": { "file": "report.go", "symbol": "Render" },
  "evidence_text": ["…", "…"],
  "evidence_origin": ["call", "diff"],
  "status": "confirmed",
  "flags": [],
  "possibly_related": [],
  "merged": [],
  "fix": null,
  "history": []
}
```

| Key | Content |
|---|---|
| `id` | Unique within the run; links verdicts, commits and report |
| `round` | Round in which the finding appeared |
| `anchor` | File and enclosing symbol of the first evidence; `symbol` is `null` outside code |
| `evidence_text` | Cited lines, copied when the finding is created: needed for deduplication once lines move |
| `evidence_origin` | One value per evidence: `diff`, `call`, `same_class`, `history`, or `explored` (found by R on its own) |
| `status` | See below |
| `flags` | `regression`, `unverified_fix`, `out_of_scope` |
| `possibly_related` | Ids on the same anchor, not merged |
| `merged` | Absorbed findings, with their original text |
| `fix` | Last fix attempt (§7.3), or `null` |
| `history` | One entry per change: round, role, old and new status, reason |

| Status | Meaning |
|---|---|
| `proposed` | Not judged yet (stays so in M1, which has no critic) |
| `confirmed` | Accepted by C, to be fixed |
| `rejected` | Refused, with justification |
| `deleted` | Removed by reflection |
| `escalated` | Important disagreement, handed to a human |
| `fixed` | Fixed and verified by a test |
| `fixed_untested` | Fixed, test waiver accepted |

**Other messages** refer to findings by id:

- C: `finding_id`, `verdict`, `reason`, and `evidence[]` (mandatory for `DISAGREE_EVIDENCE`).
- Reflection: deletions only, with `finding_id` and `reason`.
- Final report: findings, merges, number of findings dropped per reason, `fixed_untested` listed separately with their `alternative_check`, cost and stop reason.

## 6. Model selection and cost

### 6.1 Rationale

The critic exists to break correlated errors. Two instances of the same model share blind spots and tend to agree with each other (false consensus), so **different models are the default**. But a strong second model can double the cost of the inner loop, so the choice is **configurable** and its cost **visible**.

### 6.2 Configuration

```yaml
models:
  reviewer:   { provider: anthropic, model: <strong-model> }
  critic:     { provider: <other>,   model: <other-model> }
  reflection: { provider: anthropic, model: <cheap-model> }
  fixer:      { provider: anthropic, model: <strong-model> }

critic_strategy: different_model   # different_model | same_model | auto

pricing:                            # optional overrides, USD per million tokens
  <other-model>: { input: ..., output: ..., cache_read: ... }
```

- `different_model`: use `models.critic` as configured.
- `same_model`: C reuses R's model with a distinct adversarial prompt. Cheapest option, weakest diversity.
- `auto`: start with `same_model`; switch to `models.critic` only for findings with severity `important`, or when the diff touches paths flagged as sensitive (`security_paths` glob). Diversity is spent where it pays off.

### 6.3 Cost accounting

- Every call logs input / output / cache tokens and the **dollar cost** computed from the pricing table.
- **Model prices** let users pick any model and stay within budget (decision 19). They come from [models.dev](https://github.com/anomalyco/models.dev) (MIT): a scheduled job fetches its API, keeps only the fields `nyw` needs, validates them and opens a PR; the merged snapshot is embedded in the binary with its date and license notice. Prices are never downloaded during a run, so runs are reproducible and no external service can alter the budget.
- A price declared in `pricing` always wins: local model (0), negotiated rate, or model too recent for the snapshot.
- **Unknown price**: `nyw` refuses to start and prints the line to add. It never assumes 0.
- **Before each call**, the orchestrator computes its maximum cost (input tokens + output cap, at the model's price, plus a safety margin because token counts are approximate). If it exceeds the remaining budget, the call is not made. After the call, the cost is computed from the tokens reported by the provider.
- Community prices can be wrong: reports say *estimated* cost, and the token cap stays active alongside the dollar cap.
- `nyw models` lists known models, their prices and the snapshot date; `nyw estimate` details the expected cost per role for the configured models.
- Budgets can be expressed in tokens **and/or** dollars (§8). The orchestrator enforces whichever is hit first.
- **Pre-run estimate**: from diff size × configured rounds × per-role average tokens (learned from `run.jsonl` history, or a conservative default). If the estimate exceeds the budget, the run refuses to start unless `--force` is passed, or downgrades to `critic_strategy: same_model` if `allow_downgrade: true`.
- The evaluation (§11) reports cost per configuration, so the choice of critic model is backed by data rather than intuition.

## 7. Fixer protocol

The fixer is the only role that changes code, so its contract with the orchestrator is strict. **F reports; the orchestrator verifies.** Nothing F claims is trusted without an independent check.

### 7.1 Lifecycle of one outer round

```
Orchestrator                                Fixer F (isolated)
────────────                                ──────────────────
1. create/refresh worktree
   on branch review/<run-id>
2. write fix_request.json  ───────────────►  3. read request
                                             4. per finding:
                                                reproduce → fix → run targeted test
                                                (or file a test_waiver),
                                                or reject with justification
                                             5. commit each fix separately
                                                (message: "fix(<finding-id>): ...")
                                             6. write fix_report.json
7. read + validate report   ◄───────────────
8. verify independently:
   - scope check (touched files)
   - full pre-checks + test suite
   - each claimed commit exists
   - test_waivers: one batched call to C
9. update ledger statuses
10. new diff = base..worktree HEAD
    → next outer round (or stop)
```

F is invoked as **one bounded agent call per outer round** (a headless agent process with a tool allow-list), not a long-lived process. It has no channel to R or C and no memory between rounds beyond what the request contains.

### 7.2 `fix_request.json` (orchestrator → F)

```json
{
  "run_id": "2026-12-18T21-05-abc123",
  "round": 1,
  "worktree": "/abs/path/.worktrees/review-abc123",
  "base_ref": "main",
  "findings": [ { "...": "validated findings, status=confirmed" } ],
  "allowed_paths": ["src/**", "tests/**"],
  "budget": { "max_tool_calls": 30, "max_output_tokens": 8000, "timeout_s": 300 }
}
```

### 7.3 `fix_report.json` (F → orchestrator)

```json
{
  "run_id": "...",
  "round": 1,
  "results": [
    {
      "finding_id": "…",
      "outcome": "fixed | rejected | not_reproduced | skipped_budget",
      "justification": "required unless outcome=fixed",
      "repro_test": "tests/test_stats.py::test_mean_empty",
      "test_waiver": null,
      "commit": "a1b2c3d",
      "files_touched": ["src/stats.py", "tests/test_stats.py"]
    }
  ]
}
```

A failing test is **mandatory** for every fix. When one is impractical (e.g. concurrency), F sets `repro_test` to `null` and files a waiver instead:

```json
"repro_test": null,
"test_waiver": {
  "category": "concurrency",
  "justification": "The race needs a precise interleaving of two goroutines",
  "attempted": "100 parallel runs with -race, no failure observed",
  "alternative_check": "Every access to the map is now under mu"
}
```

- `category`: `concurrency`, `external_dependency`, `environment`, `non_deterministic` or `not_executable`. There is deliberately no `other`: anything else is not eligible for a waiver.
- `attempted`: what F tried, or why nothing could be tried. `alternative_check`: how to verify the fix without a test.
- Exactly one of `repro_test` and `test_waiver` is expected. If both are set, the test is verified and the waiver ignored.
- Only F can file a waiver: R cannot declare a bug untestable.

The orchestrator stores the attempt in the finding's `fix` key: `round`, `commit`, `files_touched`, `repro_test`, `test_waiver`, plus C's answer in `test_waiver.review` (`verdict`: `AGREE` or `DISAGREE`, and `reason`).

### 7.4 Orchestrator verification rules

| Check | On failure |
|---|---|
| Report is valid JSON matching schema | Whole round marked `fixer_error`; worktree reset; stop and escalate |
| Every finding has exactly one result | Missing ones become `skipped_budget` |
| `files_touched` ⊆ `allowed_paths`, and matches `git diff --name-only` for the commit | Commit reverted; finding back to `confirmed`; flagged in report |
| `repro_test` fails on parent commit, passes on fix commit (unless a `test_waiver` is filed) | Finding downgraded to `unverified_fix`; commit kept but flagged |
| `test_waiver` accepted by C (all waivers of a round batched into one critic call) | DISAGREE: finding back to `confirmed`, C's reason passed to F if a round remains. On AGREE, it becomes `fixed_untested` |
| Neither test nor waiver, or incomplete waiver | Finding flagged `unverified_fix`, without calling C |
| Full test suite and pre-checks pass on worktree HEAD | Bisect over F's commits; revert offending ones; mark findings `regression` |

### 7.5 Ledger transitions

```
confirmed ──F:fixed + verified──────────► fixed
confirmed ──F:fixed + waiver, C AGREE───► fixed_untested
confirmed ──F:fixed + waiver, C DISAGREE► confirmed
confirmed ──F:rejected / not_reproduced─► rejected (justification stored)
confirmed ──F:skipped_budget────────────► confirmed (carried to next round or report)
confirmed ──verification failed─────────► confirmed + flag (regression / unverified_fix)
```

- `rejected` findings are shown to R in the next round with F's justification. R may **reopen** one only by providing new evidence (a different failure scenario), which C must AGREE with. This prevents ping-pong between R and F.
- The orchestrator never merges or pushes. The result is the `review/<run-id>` branch plus a report; the human decides.

### 7.6 Ledger deduplication

The two possible errors do not cost the same: a wrong merge silently hides a real bug, a missed merge costs a few tokens and a visible duplicate. When in doubt, both findings are kept (decision 16).

- **Anchor**: file + enclosing symbol, never a line number. Outside any symbol (e.g. config), the file alone.
- **Declared duplicate**: R sees the ledger and may set `duplicate_of: <id>`. The orchestrator merges only if the id exists, the anchor is the same **and** at least one evidence line is shared.
- **Undeclared duplicate**: same anchor, same category and same evidence lines → merged automatically.
- **Anything else on the same anchor**: both are kept and linked as `possibly_related`.

Evidence lines are compared as normalized text (whitespace ignored), so shifted code still matches. Every merge is logged and listed in the report with the merged finding's original text.

Known limits: two distinct bugs on the same line with the same category are merged (hence the list in the report); a renamed or moved symbol makes its findings reappear once. Text similarity and LLM arbitration are deferred until measurements show a need.

### 7.7 `fix_mode`

- `batch` (default): one F call for all findings of the round. Cheaper (shared context), but one bad fix can contaminate others; mitigated by per-finding commits and bisect.
- `per_finding`: one F call per finding. Cleaner isolation, higher cost. Compared with `batch` in the evaluation (§11).

## 8. Budgets and stop criteria

### 8.1 Budgets (conservative defaults, all configurable)

| Parameter | Default | Scope |
|---|---|---|
| `max_outer_rounds` | 2 | editing loop |
| `max_inner_rounds` | 3 | R ↔ C debate (AR uses ~5) |
| `max_tool_calls_per_agent` | 15 (F: 30) | per agent call |
| `max_output_tokens` | 2,000 (F: 8,000) | per call |
| `max_total_tokens` | 200,000 | per run (hard) |
| `max_total_usd` | 1.00 | per run (hard) |
| `max_blast_radius_tokens` | **[TBD]** | blast-radius excerpts, per run |
| `max_diff_lines` | 1,500 | provisional: threshold and splitting to be set from measurements; any split is done deterministically by the orchestrator |
| `timeout` | 10 min | per run |

All budgets are **enforced in code**, never merely requested in a prompt.

### 8.2 Stop criteria (first one that holds)

1. No `important` finding after the inner loop → **accepted**.
2. All new findings are already in the ledger → **converged**.
3. Confirmed findings do not decrease between two outer rounds → **diminishing returns**.
4. Any budget hit → **stop and escalate**, with a partial report.
5. Fixer error or unrecoverable regression → **stop and escalate**.

### 8.3 Unresolved disagreements

A `DISAGREE_EVIDENCE` still unresolved after the inner loop makes the finding `rejected`: C brought evidence that R could not answer. It stays listed in the report.

A `DISAGREE_CONCERN` still unresolved after the inner loop is **escalated to a human when its severity is `important`**. Escalation can be turned off (`escalation.enabled: false`). What happens to the others (lower severity, or escalation off) is **[TBD]** (§15). A score-based mode is deferred until evaluation data allows calibration.

## 9. Cost control techniques

- **Free pre-checks** first: don't pay an LLM for what a linter finds.
- **Path filtering**: docs, lockfiles, generated files and binaries excluded (glob rules, first match wins).
- **Prompt caching**: stable prefix (instructions + repo conventions), diff at the end.
- **Short structured outputs** (JSON), no prose.
- **Per-role models** (§6), with a cheap model for reflection.
- **Per-file parallelism** for R when the diff touches independent modules.

## 10. Security model

- **Observed content is data.** The diff, code comments and PR descriptions may contain prompt injections. They are delimited in prompts, and read-only roles cannot execute anything.
- **Isolated fixer**: dedicated `git worktree`, no network, no `push`, tool allow-list, path allow-list checked by the orchestrator (§7.4).
- **CI**:
  - review-only, minimal permissions (`contents: read`, `pull-requests: write`);
  - **never** expose secrets to fork code; no `pull_request_target` combined with checking out the PR head;
  - bring-your-own API key.
- **Hard budgets** double as protection against a malicious PR designed to burn tokens.

## 11. Evaluation

### 11.1 Datasets

- **Internal**: ~20 PRs with known injected bugs (off-by-one, null handling, race, SQL injection…) and ~10 **clean** PRs to measure false positives. Some injected bugs must break files the PR does not touch, to measure the blast radius.
- **External**: a subset of **MCR-Bench** (multi-round review) and/or **SWR-Bench**. **[TBD]** subset size given budget.

### 11.2 Configurations

| ID | Configuration |
|---|---|
| B0 | Single-pass review (plain prompt) |
| B1 | Review-then-fix (2–3 calls) |
| B2 | B0 + independent reflection |
| AR-same | Full loop, `critic_strategy: same_model` |
| AR-diff | Full loop, `critic_strategy: different_model` |
| AR-auto | Full loop, `critic_strategy: auto` |

Fixer variants: `fix_mode: batch` (default) vs `per_finding`, on the same full-loop configuration.

Context variants, on the same PRs and model: diff only, `nyw` context without git history, `nyw` context with it, and oracle context (the right excerpts, chosen by hand). The oracle tells whether a miss comes from the selection or from the model; diff only checks that added context does not hurt.

### 11.3 Metrics

- Precision, recall, F1 (matched to ground truth; LLM judge **plus** manual check on a sample)
- **Recall on bugs outside the changed files**, reported separately (blast radius)
- **Valid findings deleted by reflection**, from the logged deletions
- **Deduplication errors**: wrong merges and missed duplicates, from the logged merges
- Total tokens and **USD per PR**, broken down by role
- Mean rounds before stop, distribution of stop reasons
- Fixer outcomes: verified fixes, `fixed_untested`, `unverified_fix`, **regressions introduced** (a proxy for sycophancy)
- **Cost-effectiveness plot**: F1 vs USD per configuration (Pareto frontier)

Results go in `EVAL.md`, with scripts to reproduce them. The harness is written in Python and calls `nyw` as a black box, through its JSON output.

## 12. Interfaces

### CLI

```bash
nyw review   [--base main] [--config .nyw.yaml]        # review only
nyw loop     [--base main] [--max-usd 1.00] [--force]  # full loop, local
nyw estimate [--base main]                             # pre-run cost estimate, per role
nyw models                                             # known models and prices
nyw config show                                        # effective config and origin of each value
```

The evaluation is not a subcommand: it lives in `eval/` (Python) and drives the `nyw` binary.

### GitHub Action

A thin layer that downloads a released `nyw` binary, calls `nyw review` and posts findings as review comments (own adapter or via reviewdog). Triggered by label or on "ready for review"; `concurrency` cancels stale runs. `loop` is disabled in CI. The co-change signal needs a deep enough checkout (`fetch-depth`).

### Configuration (`.nyw.yaml`)

Budgets, path rules, per-role models, `critic_strategy`, pricing overrides, `escalation`, severity threshold, `security_paths`, `fix_mode`, repo conventions (injected into the cached prefix).

## 13. Repository layout (proposal)

```
.
├── go.mod
├── cmd/nyw/                # CLI entry point
├── internal/
│   ├── orchestrator/       # loops, stop logic (no LLM)
│   ├── roles/              # reviewer, critic, reflection, fixer
│   ├── protocol/           # JSON schemas: finding, fix_request, fix_report
│   ├── blastradius/        # changed symbols, usages, git co-change, ranking
│   ├── verify/             # fixer verification (scope, tests, waivers, bisect)
│   ├── prompts/            # one file per role, versioned, embedded in the binary
│   ├── tools/              # bounded tools exposed to agents
│   ├── ledger/
│   ├── budget/             # token + USD accounting, estimate
│   ├── pricing/            # PriceSource interface, embedded models.dev snapshot
│   └── providers/          # LLM interface
├── action/                 # GitHub Action (downloads a release)
├── eval/                   # Python harness: datasets, scripts, results
├── docs/adr/               # architecture decision records
├── DECISIONS.md
├── DESIGN.md
└── EVAL.md
```

Go unit tests sit next to the code they cover (`*_test.go`). `nyw` ships as a single static binary.

The orchestrator is **testable without an LLM**: roles are injected and can be replaced by deterministic fakes, including a fake fixer that returns malformed, out-of-scope or regressing reports to exercise §7.4.

## 14. Architecture decisions to write (ADRs)

One ADR per entry of `DECISIONS.md`, same numbering:

1. Deterministic orchestrator; LLMs never own control flow
2. CI is review-only; fixes are local
3. A finding requires a concrete failure scenario
4. Reflection may only delete, never add
5. Fixer reports, orchestrator verifies (file-based JSON contract)
6. Different models for R and C by default, configurable with cost tracking
7. Name: `nyw`
8. Go for the CLI/orchestrator, Python for the evaluation harness
9. `fix_mode: batch` by default
10. Mandatory failing test, with a `test_waiver` reviewed by the critic
11. Escalation of `DISAGREE_CONCERN` by severity
12. Large-diff thresholds and splitting (deferred)
13. Blast radius as a core feature
14. Blast radius: deterministic candidates and selection, triage by the reviewer
15. Reflection sees the diff plus the excerpts cited by findings
16. Ledger deduplication: declared by the reviewer, verified by the orchestrator
17. `finding` schema: minimal model output, the rest computed by the orchestrator
18. Code principles: modularity, configurability, quality
19. Model prices from models.dev, embedded as a snapshot

## 15. Open questions

1. **Blast-radius details**: which pure-Go parser (candidates: `gotreesitter`, `transit`), to be tested against plain `git grep` on real Go, Python and TypeScript repos? Which token cap?
2. **Non-escalated `DISAGREE_CONCERN`** (lower severity, or escalation off): drop, or list in the report?
3. **LLM provider(s)** for v1 (§3).
4. **Documentation split**: README / architecture / protocol / config / eval / ADRs.

Deferred until measured: large-diff thresholds and splitting (decision 12).

## 16. Milestones

| Milestone | Content | Done when |
|---|---|---|
| M1 | CLI `review`: R only, JSON, budgets, logging, pricing, blast radius (decision 14) | orchestrator tests green |
| M2 | Critic + inner loop + reflection + ledger + `critic_strategy` | convergence observed on 5 PRs |
| M3 | Internal eval set + B0/B1/AR-same/AR-diff + context variants | first `EVAL.md` with cost plot |
| M4 | Fixer protocol + verification (worktree, scope, tests, bisect) | zero unflagged regressions on internal set |
| M5 | GitHub Action (review-only) + dogfooding | the tool reviews its own PRs |
| M6 | MCR/SWR-Bench subset, `auto` strategy evaluated, demo README | results published |

After M3, only if measurements justify it: `golang.org/x/tools` call graph for Go, and PR/issue intent as extra input (untrusted text, see §10).

## References

- Adversarial Review: Structured Disagreement for Grounded Agentic Code Review — arXiv:2608.18167 (ICML 2026)
- OpenCodeReview: Determinism over Non-Determinism for Cost-Effective Agent-Based Code Review — arXiv:2608.09290, github.com/alibaba/open-code-review
- SWR-Bench — arXiv:2509.01494
- CR-Bench — arXiv:2603.11078
- MCR-Bench — arXiv:2608.27442
- Review-then-fix — arXiv:2603.03406
- Ripple: From Seed to Scope: Reasoning to Identify Change Impact Sets — ICSE 2026
- PR-Agent (Apache-2.0), anthropics/claude-code-action, reviewdog
