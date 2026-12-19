# ADR 8: Go for the tool, Python for the evaluation

Status: accepted. Numbered as in [DECISIONS.md](../../DECISIONS.md).

## Context

`nyw` must be easy to install locally and in CI. Its evaluation needs datasets, statistics and plots.

## Decision

The CLI and orchestrator are written in Go and ship as a single static binary. The evaluation harness is written in Python and calls `nyw` as a black box, through its JSON output.

## Alternatives considered

A single language for both, Python or TypeScript: simpler to maintain, but users would need a runtime and its dependencies.

## Consequences

- The GitHub Action only downloads a released binary.
- The evaluation exercises the same binary as users do.
- No cgo, which rules out some libraries, including the usual tree-sitter bindings.
- Two toolchains to maintain.
