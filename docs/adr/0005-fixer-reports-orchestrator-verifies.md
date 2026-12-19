# ADR 5: the fixer reports, the orchestrator verifies

Status: accepted. Numbered as in [DECISIONS.md](../../DECISIONS.md).

## Context

The fixer is the only role that changes code. A model can claim a bug is fixed when it is not, touch unrelated files or introduce a regression.

## Decision

The fixer works in an isolated worktree and describes its work in `fix_report.json`. The orchestrator trusts none of it: it checks the files touched, the commits, the test that must fail before and pass after, and the full test suite. See the [verification rules](../protocol.md#verification-rules).

## Alternatives considered

Trusting the fixer's report, or asking another LLM to judge the fix: cheaper to build, but a claim would be checked by another claim.

## Consequences

- One commit per finding, so that a bad fix can be found by bisection and reverted.
- Bugs that cannot reasonably be tested need a waiver, reviewed by the critic and listed separately in the report.
- Verification takes time: the test suite runs at every outer round.
