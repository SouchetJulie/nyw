// Package orchestrator owns the control flow of a review: rounds, budgets,
// stop criteria and escalation. It contains no LLM call of its own.
//
// It depends on interfaces only. Importing a concrete LLM provider, that is
// any package under internal/providers/, is rejected by the linter.
package orchestrator
