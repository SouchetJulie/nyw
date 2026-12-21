# Evaluation

## Datasets

- **Internal**: ~20 PRs with known injected bugs (off-by-one, null handling, race, SQL injection…) and ~10 **clean** PRs to measure false positives. Some injected bugs must break files the PR does not touch, to measure the blast radius.
- **External**: a subset of **MCR-Bench** (multi-round review) and/or **SWR-Bench**. **[TBD]** subset size given budget.

## Configurations

| ID      | Configuration                                 |
| ------- | --------------------------------------------- |
| B0      | Single-pass review (plain prompt)             |
| B1      | Review-then-fix (2–3 calls)                   |
| B2      | B0 + independent reflection                   |
| AR-same | Full loop, `critic_strategy: same_model`      |
| AR-diff | Full loop, `critic_strategy: different_model` |
| AR-auto | Full loop, `critic_strategy: auto`            |

Fixer variants: `fix_mode: batch` (default) vs `per_finding`, on the same full-loop configuration.

Context variants, on the same PRs and model: diff only, `nyw` context without git history, `nyw` context with it, and oracle context (the right excerpts, chosen by hand). The oracle tells whether a miss comes from the selection or from the model; diff only checks that added context does not hurt.

## Metrics

- Precision, recall, F1 (matched to ground truth; LLM judge **plus** manual check on a sample)
- **Recall on bugs outside the changed files**, reported separately (blast radius)
- **Valid findings deleted by reflection**, from the logged deletions
- **Deduplication errors**: wrong merges and missed duplicates, from the logged merges
- **Real bugs among `disputed` findings**, to check that listing them without a fix is the right choice
- Total tokens and **USD per PR**, broken down by role
- Mean rounds before stop, distribution of stop reasons
- Fixer outcomes: verified fixes, `fixed_untested`, `unverified_fix`, **regressions introduced** (a proxy for sycophancy)
- **Cost-effectiveness plot**: F1 vs USD per configuration (Pareto frontier)

Results go in `EVAL.md`, with scripts to reproduce them. The harness is written in Python and calls `nyw` as a black box, through its JSON output.

## References

- SWR-Bench — arXiv:2509.01494
- CR-Bench — arXiv:2603.11078
- MCR-Bench — arXiv:2608.27442
- Review-then-fix — arXiv:2603.03406
