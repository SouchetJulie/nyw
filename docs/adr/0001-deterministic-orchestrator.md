# ADR 1: deterministic orchestrator

Status: accepted. Numbered as in [DECISIONS.md](../../DECISIONS.md).

## Context

A review loop must stop on its own, respect a budget and behave the same way twice. An LLM that decides what to do next guarantees none of this, and the code it reads may contain prompt injections.

## Decision

Plain code owns the control flow: rounds, budgets, stop criteria, ledger and escalation. LLMs only produce findings, verdicts and fixes. They never talk to each other: every message goes through the orchestrator as validated JSON.

## Alternatives considered

An orchestrating agent that calls the other roles itself: more flexible, but its cost and stopping point cannot be guaranteed.

## Consequences

- Budgets are limits enforced in code, not instructions in a prompt.
- The orchestrator can be tested without an LLM, using fake roles.
- Any new behaviour must be written explicitly; the loop does not adapt by itself.
