// Package protocol defines the messages exchanged between the orchestrator
// and the roles, starting with the finding (docs/protocol.md, decision 17).
//
// Everything a model writes is untrusted input: it is decoded field by field,
// validated, and either dropped with a reason or completed by the
// orchestrator with what it can compute itself.
package protocol

import (
	"encoding/json"
	"strconv"
)

// Category classifies a finding. The set is closed: an unknown value is
// replaced by CategoryOther, which never triggers an automatic merge.
type Category string

// Finding categories.
const (
	CategoryLogic         Category = "logic"
	CategoryBoundary      Category = "boundary"
	CategoryArithmetic    Category = "arithmetic"
	CategoryNull          Category = "null"
	CategoryConcurrency   Category = "concurrency"
	CategorySecurity      Category = "security"
	CategoryErrorHandling Category = "error_handling"
	CategoryResource      Category = "resource"
	CategoryAPIContract   Category = "api_contract"
	CategoryOther         Category = "other"
)

var categories = setOf(
	CategoryLogic, CategoryBoundary, CategoryArithmetic, CategoryNull,
	CategoryConcurrency, CategorySecurity, CategoryErrorHandling,
	CategoryResource, CategoryAPIContract, CategoryOther,
)

// Severity tells how bad a finding is.
type Severity string

// Finding severities.
const (
	// SeverityImportant is a wrong result, a crash, a vulnerability or data loss.
	SeverityImportant Severity = "important"
	// SeverityMinor has a limited effect.
	SeverityMinor Severity = "minor"
)

var severities = setOf(SeverityImportant, SeverityMinor)

// Side tells which version of a file a citation refers to.
type Side string

// Sides of a change.
const (
	// SideOld is the version before the change: deleted lines live there.
	SideOld Side = "old"
	// SideNew is the version after the change. It is the default.
	SideNew Side = "new"
)

var sides = setOf(SideOld, SideNew)

// Status is where a finding stands in the review.
type Status string

// Finding statuses.
const (
	StatusProposed      Status = "proposed"
	StatusConfirmed     Status = "confirmed"
	StatusRejected      Status = "rejected"
	StatusDeleted       Status = "deleted"
	StatusEscalated     Status = "escalated"
	StatusDisputed      Status = "disputed"
	StatusFixed         Status = "fixed"
	StatusFixedUntested Status = "fixed_untested"
)

// Origin tells how the reviewer came to see a piece of evidence.
type Origin string

// Evidence origins.
const (
	OriginDiff      Origin = "diff"
	OriginCall      Origin = "call"
	OriginSameClass Origin = "same_class"
	OriginHistory   Origin = "history"
	// OriginExplored is evidence the reviewer found on its own.
	OriginExplored Origin = "explored"
)

// Flag marks a finding for the report.
type Flag string

// Finding flags.
const (
	FlagRegression    Flag = "regression"
	FlagUnverifiedFix Flag = "unverified_fix"
	FlagOutOfScope    Flag = "out_of_scope"
)

// Scenario describes the bug concretely.
type Scenario struct {
	Trigger  string `json:"trigger"`
	Expected string `json:"expected"`
	Actual   string `json:"actual"`
}

// LineRange is an inclusive range of 1-based line numbers. It is written
// "42" for a single line and "42-44" otherwise.
type LineRange struct {
	Start int
	End   int
}

// Len returns the number of lines in the range.
func (r LineRange) Len() int {
	return r.End - r.Start + 1
}

func (r LineRange) String() string {
	if r.Start == r.End {
		return strconv.Itoa(r.Start)
	}

	return strconv.Itoa(r.Start) + "-" + strconv.Itoa(r.End)
}

// MarshalText writes the range as the reviewer writes it.
func (r LineRange) MarshalText() ([]byte, error) {
	return []byte(r.String()), nil
}

// UnmarshalText reads a range written by MarshalText, so that a stored
// finding can be loaded again.
func (r *LineRange) UnmarshalText(text []byte) error {
	parsed, err := parseLineRange(string(text))
	if err != nil {
		return err
	}

	*r = parsed

	return nil
}

// Evidence cites lines proving a bug.
type Evidence struct {
	File  string    `json:"file"`
	Lines LineRange `json:"lines"`
	Side  Side      `json:"side"`
}

// Written holds what the reviewer writes, once validated.
type Written struct {
	Title    string   `json:"title"`
	Category Category `json:"category"`
	Severity Severity `json:"severity"`
	Scenario Scenario `json:"scenario"`
	// Evidence is never empty; the first one locates the bug.
	Evidence []Evidence `json:"evidence"`
	// DuplicateOf is the id of a known finding, or nil.
	DuplicateOf *string `json:"duplicate_of"`
}

// Anchor locates a finding for deduplication: a file and its enclosing
// symbol, never a line number.
type Anchor struct {
	File string `json:"file"`
	// Symbol is nil outside code.
	Symbol *string `json:"symbol"`
}

// Change records one status change of a finding.
type Change struct {
	Round  int    `json:"round"`
	Role   string `json:"role"`
	From   Status `json:"from"`
	To     Status `json:"to"`
	Reason string `json:"reason"`
}

// Finding is a validated finding, completed by the orchestrator.
type Finding struct {
	ID    string `json:"id"`
	Round int    `json:"round"`
	Written
	Anchor Anchor `json:"anchor"`
	// EvidenceText holds the cited lines, one entry per evidence, copied when
	// the finding is created so that deduplication still works once lines move.
	EvidenceText []string `json:"evidence_text"`
	// EvidenceOrigin holds one origin per evidence.
	EvidenceOrigin  []Origin  `json:"evidence_origin"`
	Status          Status    `json:"status"`
	Flags           []Flag    `json:"flags"`
	PossiblyRelated []string  `json:"possibly_related"`
	Merged          []Written `json:"merged"`
	// Fix is the last fix report (fixer protocol, M4), or nil. A pointer, so
	// that a stored null is loaded back as nil.
	Fix     *json.RawMessage `json:"fix"`
	History []Change         `json:"history"`
}

func setOf[T comparable](values ...T) map[T]bool {
	set := make(map[T]bool, len(values))
	for _, v := range values {
		set[v] = true
	}

	return set
}
