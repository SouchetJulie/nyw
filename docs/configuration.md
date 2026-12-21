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

From strongest to weakest (decision 23 adds extended files to decision 18):

1. CLI flags: `--base`, `--max-usd`
2. Environment variables: `NYW_` and the key in upper case, levels joined by `_` (`NYW_MAX_TOTAL_USD`, `NYW_MODELS_REVIEWER_MODEL`); lists and `pricing` cannot be set this way
3. `.nyw.yaml` in the repository (or `--config <file>`)
4. Files listed in its `extends` key
5. User settings: `~/.nyw/config.yaml` (`%USERPROFILE%\.nyw\config.yaml` on Windows), same format
6. Defaults

- An unknown or invalid key is an error, never ignored, in a file and among `NYW_*` variables alike. All errors are reported at once, with file and line.
- **API keys are read from the environment only** (`ANTHROPIC_API_KEY`). A file key that looks like a secret (`api_key`, `token`, `password`…) or a value that looks like a key (`sk-…`, `ghp_…`) is an error, and its value is never repeated in the message.
- Files are at most 64 KiB, hold at most one YAML document (an empty file or one with only comments is fine), and may not use anchors or aliases. A repository file that is a symbolic link is refused, locally and in CI alike. Model names in `pricing` are at most 100 printable characters.
- `base` comes from `--base`, `NYW_BASE` or the user settings, never from the repository: in CI, the repository file is read from the base itself.
- **Not configurable**: control by the orchestrator, evidence checks, and the rule that `nyw` never pushes or merges.

### CI mode

**In CI, the configuration is read from the base branch, never from the PR**: otherwise a malicious PR could raise the budget or hide files from the review. CI mode is on when `CI` is true (set by GitHub Actions, GitLab CI and most others) or with `--ci`, which also reproduces CI behaviour locally.

- `.nyw.yaml` and the files it extends by relative path are read with git from `--base` (e.g. `origin/main`). The checkout must include it (`fetch-depth: 0`).
- No `.nyw.yaml` on the base: defaults apply. The working tree is never used as a fallback. A file given with `--config` must exist.
- **Limit**: flags and `NYW_*` variables are stronger than the base branch. On GitHub's `pull_request` event, the workflow file itself comes from the PR, so a PR from the same repository can change them (forks get no secrets). Protecting the workflow is the job of the GitHub Action (M5) and of branch protection, not of `nyw`.

### Extending a shared policy

```yaml
extends:
  - path: .nyw/policy.yaml             # relative to the repository, or absolute
  - url: https://example.com/nyw.yaml  # HTTPS only
    sha256: 3f5a…                      # required: the file is refused if it differs
```

- Later files override earlier ones; `.nyw.yaml` overrides them all. Extended files cannot extend others.
- A URL is downloaded at most once: verified files are kept in `~/.nyw/cache`, named by digest. Its query string is never shown.
- An absolute path is read as is, in CI too: the CI job put it there.

### Path rules

`paths` lists globs, as in `.gitignore`: a rule includes matching files, `!` excludes them, and the **last** matching rule wins. Rules add up across sources, weakest first, so the repository can override a shared policy:

```yaml
paths: ["**", "!docs/**", "docs/api/**"]
```

### `nyw config show`

Prints each effective value and its origin (flag, variable, `file:line`, `file@ref:line`, URL, or default). API keys appear only as `set` or `not set`.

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
