# Configuration and interfaces

## Command line

```bash
nyw review   [--base main] [--config .nyw.yaml]        # review only
nyw loop     [--base main] [--max-usd 1.00] [--force]  # full loop, local
nyw estimate [--base main]                             # pre-run cost estimate, per role
nyw models                                             # known models and prices
nyw config show                                        # effective config and origin of each value
```

The evaluation is not a subcommand: it lives in `eval/` (Python) and drives the `nyw` binary.

## GitHub Action

A thin layer that downloads a released `nyw` binary, calls `nyw review` and posts findings as review comments (own adapter or via reviewdog). Triggered by label or on "ready for review"; `concurrency` cancels stale runs. `loop` is disabled in CI. The co-change signal needs a deep enough checkout (`fetch-depth`).

## Configuration file (`.nyw.yaml`)

Budgets, path rules, per-role models, `critic_strategy`, pricing overrides, `escalation`, severity threshold, `security_paths`, `fix_mode`, repo conventions (injected into the cached prefix).

### Precedence and validation

1. CLI flags
2. Environment variables
3. `.nyw.yaml` in the repository
4. User settings
5. Defaults

- An unknown or invalid key is an error, never ignored.
- **In CI, the configuration is read from the base branch, never from the PR**: otherwise a malicious PR could raise the budget.
- **Not configurable**: control by the orchestrator, evidence checks, and the rule that `nyw` never pushes or merges.

## Models

The critic exists to break correlated errors. Two instances of the same model share blind spots and tend to agree with each other (false consensus), so **different models are the default**. But a strong second model can double the cost of the inner loop, so the choice is **configurable** and its cost **visible**.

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

### Providers

Two adapters in v1 (decision 21):

| Adapter             | Covers                                                                                                                                           | Milestone |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------ | --------- |
| `anthropic`         | Anthropic API                                                                                                                                    | M1        |
| `openai_compatible` | OpenAI, and any service with a compatible API through a configurable base URL: gateways such as OpenRouter, local servers such as Ollama or vLLM | M2        |

- Compatibility varies between services. At startup, `nyw` checks that each configured model supports tool calls and reports its token usage, and refuses to start with a clear message otherwise.
- API keys are read from the environment only. A key found in `.nyw.yaml` is an error.
- The agent used as fixer is chosen in M4.

## Cost accounting

- Every call logs input / output / cache tokens and the **dollar cost** computed from the pricing table.
- **Model prices** let users pick any model and stay within budget (decision 19). They come from [models.dev](https://github.com/anomalyco/models.dev) (MIT): a scheduled job fetches its API, keeps only the fields `nyw` needs, validates them and opens a PR; the merged snapshot is embedded in the binary with its date and license notice. Prices are never downloaded during a run, so runs are reproducible and no external service can alter the budget.
- A price declared in `pricing` always wins: local model (0), negotiated rate, or model too recent for the snapshot.
- **Unknown price**: `nyw` refuses to start and prints the line to add. It never assumes 0.
- **Before each call**, the orchestrator computes its maximum cost (input tokens + output cap, at the model's price, plus a safety margin because token counts are approximate). If it exceeds the remaining budget, the call is not made. After the call, the cost is computed from the tokens reported by the provider.
- Community prices can be wrong: reports say _estimated_ cost, and the token cap stays active alongside the dollar cap.
- `nyw models` lists known models, their prices and the snapshot date; `nyw estimate` details the expected cost per role for the configured models.
- Budgets can be expressed in tokens **and/or** dollars ([budgets](#budgets)). The orchestrator enforces whichever is hit first.
- **Pre-run estimate**: from diff size × configured rounds × per-role average tokens (learned from `run.jsonl` history, or a conservative default). If the estimate exceeds the budget, the run refuses to start unless `--force` is passed, or downgrades to `critic_strategy: same_model` if `allow_downgrade: true`.
- The [evaluation](evaluation.md) reports cost per configuration, so the choice of critic model is backed by data rather than intuition.

## Budgets

Conservative defaults, all configurable.

| Parameter                  | Default          | Scope                                                                                                                     |
| -------------------------- | ---------------- | ------------------------------------------------------------------------------------------------------------------------- |
| `max_outer_rounds`         | 2                | editing loop                                                                                                              |
| `max_inner_rounds`         | 3                | R ↔ C debate (AR uses ~5)                                                                                                 |
| `max_tool_calls_per_agent` | 15 (F: 30)       | per agent call                                                                                                            |
| `max_output_tokens`        | 2,000 (F: 8,000) | per call                                                                                                                  |
| `max_total_tokens`         | 200,000          | per run (hard)                                                                                                            |
| `max_total_usd`            | 1.00             | per run (hard)                                                                                                            |
| `max_blast_radius_tokens`  | **[TBD]**        | blast-radius excerpts, per run                                                                                            |
| `max_diff_lines`           | 1,500            | provisional: threshold and splitting to be set from measurements; any split is done deterministically by the orchestrator |
| `timeout`                  | 10 min           | per run                                                                                                                   |

All budgets are **enforced in code**, never merely requested in a prompt.

## Stop criteria

The first one that holds applies.

1. No `important` finding after the inner loop → **accepted**.
2. All new findings are already in the ledger → **converged**.
3. Confirmed findings do not decrease between two outer rounds → **diminishing returns**.
4. Any budget hit → **stop and escalate**, with a partial report.
5. Fixer error or unrecoverable regression → **stop and escalate**.
