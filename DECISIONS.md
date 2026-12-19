# nyw — decision log

> **nyw** — "No, you're wrong — and here is why."
> Pronounced /njuː/, like "new".

Short log of decisions so far. Only the major ones get a full ADR, with the same number: [1](docs/adr/0001-deterministic-orchestrator.md), [5](docs/adr/0005-fixer-reports-orchestrator-verifies.md), [8](docs/adr/0008-go-and-python.md), [14](docs/adr/0014-deterministic-blast-radius.md).

| # | Decision | Status | Notes |
|---|---|---|---|
| 1 | Deterministic orchestrator; LLMs never own control flow | Accepted | Agents communicate only through the orchestrator, as validated JSON |
| 2 | CI is review-only; the review → fix loop runs locally | Accepted | |
| 3 | A finding requires a concrete failure scenario | Accepted | Findings without one are dropped before any further call |
| 4 | Reflection pass may only delete findings, never add | Accepted | From OpenCodeReview |
| 5 | Fixer reports, orchestrator verifies | Accepted | File-based contract: `fix_request.json` / `fix_report.json`; scope check, tests, bisect on regression |
| 6 | Reviewer and critic use different models by default; `critic_strategy` configurable (`different_model` / `same_model` / `auto`) with cost tracking | Accepted | Pricing: see 19 |
| 7 | Name: `nyw` | Accepted | npm `nyw` taken (abandoned; npm does not transfer for inactivity). Not needed if distributed as a Go binary; fallback `@<scope>/nyw` |
| 8 | Go for CLI/orchestrator, Python for the evaluation harness | Accepted | Single static binary; Action downloads a release. Eval calls `nyw` as a black box via JSON |
| 9 | `fix_mode: batch` by default | Accepted | Cost-saving; compare with `per_finding` in eval |
| 10 | `require_failing_test` mandatory; fixer may file a `test_waiver` (category + justification), reviewed by the critic | Accepted | All waivers of a round batched into one critic call. AGREE → `fixed_untested`; DISAGREE → back to `confirmed` |
| 11 | `DISAGREE_CONCERN` escalates to a human by severity (`important` only); escalation can be enabled/disabled | Accepted | Score-based mode deferred until eval data allows calibration |
| 12 | Large-diff thresholds and splitting | Deferred | Measure in practice first. Orchestrator splits deterministically if needed |
| 13 | Context beyond the diff ("blast radius") is a core feature; recall on bugs outside the changed files is reported separately in eval | Accepted (principle) | Implementation: see 14 |
| 14 | Blast radius built in-house as a thin deterministic layer: changed symbols (pure-Go parser) → usages by name, 1 hop → git co-change; ranked excerpts with their origin, under a dedicated token cap; triage by the reviewer, no extra LLM call | Accepted | No ready-made tool fits (multi-language, no cgo, ranking, token budget). Parser to be validated against `git grep`. Eval: diff only / `nyw` context with and without history / oracle. Later, if measured useful: Go call graph, PR intent. No embeddings, no full in-house graph |
| 15 | Reflection sees the diff plus the excerpts cited by each finding, read by the orchestrator itself | Accepted | Evidence (`file:lines`) is mandatory; a finding with a non-existent citation is dropped before the call. Reflection never sees the R/C debate. Deletions are logged to count valid findings lost in eval |
| 16 | Ledger deduplication: the reviewer declares `duplicate_of`, the orchestrator verifies (same file + symbol, and at least one shared evidence line). Undeclared: merged only if anchor, category and evidence are all the same. Otherwise both kept and linked | Accepted | A wrong merge hides a bug, a missed one only costs tokens. Merges are logged and listed in the report. No extra LLM call; text similarity and LLM arbitration deferred until measured |
| 17 | `finding` schema: the reviewer writes only title, category, severity, scenario (`trigger` / `expected` / `actual`), evidence and `duplicate_of`; the orchestrator computes the rest, including a `fix` block with the `test_waiver` | Accepted | At least one evidence must be in the diff. Two severities (`important`, `minor`), closed categories, no confidence score, no suggested fix. Extends 10: waiver also needs `attempted` and `alternative_check`, closed categories without `other`. Unresolved `DISAGREE_EVIDENCE` → `rejected`, kept in the report |
| 18 | Code principles: modularity (small Go interfaces for LLM provider, role, language parser, context source, output; the orchestrator depends only on them, enforced by a linter; no runtime plugins), configurability (CLI flags > environment > `.nyw.yaml` > user settings > defaults; unknown or invalid keys are errors; `nyw config show` prints each value and its origin), quality (`gofmt`, `golangci-lint`, `go test -race`, `govulncheck` in CI; fake roles; fuzzing of model-written JSON; minimum coverage on `orchestrator`, `protocol`, `ledger`, `budget`, `verify`; few, justified dependencies) | Accepted | In CI, config is read from the base branch, never from the PR, so a malicious PR cannot raise the budget. Not configurable: orchestrator control, evidence checks, no push or merge |
| 19 | Model prices come from models.dev: filtered, dated snapshot embedded in the binary, refreshed by an automated PR; user prices always win | Accepted | Goal: any model, within budget limits. Unknown price → refuse to start, never 0. Maximum cost checked before each call. No download during a run. Behind a `PriceSource` interface. Alternative considered: `genai-prices` (Pydantic, Go package); models.dev preferred for its larger community |
| 20 | A `DISAGREE_CONCERN` that is not escalated (minor severity, or escalation off) becomes `disputed`: listed separately in the report with both arguments, never sent to the fixer, never blocks the loop | Accepted | Nothing is hidden and no extra LLM call. In CI: in the summary only, no inline comment. Eval counts the real bugs found there |
| 21 | LLM providers for v1: an Anthropic adapter (M1), then an OpenAI-compatible adapter with a configurable base URL (M2) | Accepted | The second one also covers gateways such as OpenRouter and local servers (Ollama, vLLM). Compatibility varies: a model without tool calls or token usage is refused at startup. API keys come from the environment only. Fixer agent chosen in M4 |

## Open

See the [roadmap](docs/roadmap.md#open-questions).
