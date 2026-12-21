# ADR 14: deterministic blast radius

Status: accepted. Numbered as in [DECISIONS.md](../../DECISIONS.md).

## Context

A change can break files it does not touch. Finding them requires context beyond the diff, but more context costs tokens and does not always help: one preprint, [SWE-PRBench](https://arxiv.org/html/2603.26130), reports lower review scores with enriched context. We found no existing tool combining several languages, no cgo, ranked results and a token budget.

## Decision

Build a thin layer, without any LLM call: changed symbols, usages by name at one hop, then git co-change. Ranked excerpts, each with its origin, are sent under a dedicated token cap, and the reviewer does the triage. See [architecture](../architecture.md#blast-radius).

## Alternatives considered

- **Language servers**: precise, but one server per language and a project that must load.
- **Prebuilt indexes** such as SCIP: one indexer per language, index to keep up to date.
- **Full in-house graph**: too large a project, far from the core of `nyw`.
- **LLM planning per cluster**, as in Ripple (ICSE 2026): too many calls for the budget.

## Consequences

- Search by name is noisy with common names, and misses indirect links.
- The selection is never exhaustive, and the report says so.
- The evaluation compares diff only, `nyw` context with and without git history, and an oracle.
- The parser is `gositter`, behind an internal tree interface, chosen after a test on 16 repositories against plain `git grep` and reference oracles (`go/types`, the TypeScript compiler, jedi for Python) ([decision 22](../../DECISIONS.md), [results](../../experiments/blast-radius/RESULTS.md)).
