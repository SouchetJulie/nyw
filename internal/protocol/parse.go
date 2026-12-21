package protocol

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
	"sync/atomic"
)

// ErrNotFound is returned by a Source when the cited file or lines do not
// exist in the requested version.
var ErrNotFound = errors.New("no such lines")

// Limits on what one finding may cite, so that a hostile output cannot make
// the orchestrator copy whole files into the ledger and the next prompts.
const (
	MaxEvidence      = 10 // citations per finding
	MaxEvidenceLines = 50 // lines per citation
)

var errLineRange = errors.New(`invalid line range, want "42" or "42-44"`)

// ErrMalformedOutput means the reviewer's output is not a JSON array.
var ErrMalformedOutput = errors.New("reviewer output is not a JSON array of findings")

// Source reads files in the versions before and after the change.
type Source interface {
	// Lines returns exactly the lines of the range, without line endings,
	// or an error wrapping ErrNotFound if the file or a line does not exist.
	// Only files tracked by git are read, and symbolic links are not followed:
	// a citation must not reach ignored files or anything outside the
	// repository.
	Lines(ctx context.Context, side Side, file string, lines LineRange) ([]string, error)
}

// Diff tells which lines a change touches.
type Diff interface {
	// Changed reports whether the line is deleted (SideOld) or added
	// (SideNew) by the change. Context lines are not changed.
	Changed(side Side, file string, line int) bool
}

// SymbolLocator finds the symbol enclosing a line.
type SymbolLocator interface {
	// Enclosing returns the name of the innermost symbol around the line,
	// or "" outside any symbol.
	Enclosing(ctx context.Context, side Side, file string, line int) (string, error)
}

// Provenance knows which context the reviewer was given, so that it can tell
// where a citation outside the diff comes from.
type Provenance interface {
	// Origin returns the origin of the cited lines, or false if the reviewer
	// was not given them.
	Origin(side Side, file string, lines LineRange) (Origin, bool)
}

// Sequence hands out finding ids, unique within a run.
type Sequence struct {
	last atomic.Int64
}

// Next returns a new id: F1, F2, and so on.
func (s *Sequence) Next() string {
	return "F" + strconv.FormatInt(s.last.Add(1), 10)
}

// Env is what Parse needs to check and complete findings.
type Env struct {
	// Round is the round in which the findings appear.
	Round int
	// IDs numbers the findings; share it across the whole run. Required.
	IDs *Sequence
	// Source reads the cited lines. Required.
	Source Source
	// Diff tells which cited lines are in the change. Required.
	Diff Diff
	// Symbols completes the anchor. When nil, the anchor has no symbol.
	Symbols SymbolLocator
	// Provenance sets the origin of citations outside the diff. When nil,
	// they are taken as explored by the reviewer.
	Provenance Provenance
	// KnownID reports whether an id belongs to the ledger. When nil, every
	// duplicate_of declaration is ignored.
	KnownID func(id string) bool
}

// DropReason tells why a finding was dropped.
type DropReason string

// Reasons for dropping a finding, one per finding: the first rule it breaks.
const (
	DropMalformed        DropReason = "malformed"
	DropMissingTitle     DropReason = "missing_title"
	DropInvalidSeverity  DropReason = "invalid_severity"
	DropIncomplete       DropReason = "incomplete_scenario"
	DropNoEvidence       DropReason = "no_evidence"
	DropInvalidEvidence  DropReason = "invalid_evidence"
	DropEvidenceNotFound DropReason = "evidence_not_found"
	DropNoEvidenceInDiff DropReason = "no_evidence_in_diff"
)

// Adjustment is a correction made to a finding that is kept.
type Adjustment string

// Corrections made to kept findings.
const (
	// AdjustCategoryReplaced: a missing or unknown category became "other".
	AdjustCategoryReplaced Adjustment = "category_replaced"
	// AdjustDuplicateIgnored: duplicate_of was not a known id and was ignored.
	AdjustDuplicateIgnored Adjustment = "duplicate_ignored"
)

// Result is the outcome of parsing one reviewer output.
type Result struct {
	Findings []Finding
	Dropped  map[DropReason]int
	Adjusted map[Adjustment]int
}

// Parse decodes the reviewer's output, a JSON array of findings, drops the
// invalid ones and completes the others.
//
// Keys are matched without regard to case and unknown keys are ignored.
// Category, severity and side values are trimmed and lowercased.
//
// It returns an error wrapping ErrMalformedOutput if raw is not a JSON array,
// and an error if env is incomplete or if reading the evidence fails for a
// reason other than ErrNotFound.
func Parse(ctx context.Context, raw []byte, env Env) (Result, error) {
	if env.IDs == nil || env.Source == nil || env.Diff == nil {
		return Result{}, errors.New("parse findings: IDs, Source and Diff are required")
	}

	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return Result{}, fmt.Errorf("%w: %w", ErrMalformedOutput, err)
	}

	if items == nil { // the JSON was null
		return Result{}, ErrMalformedOutput
	}

	result := Result{
		Findings: []Finding{},
		Dropped:  map[DropReason]int{},
		Adjusted: map[Adjustment]int{},
	}

	for _, item := range items {
		written, adjustments, reason := decode(item, env.KnownID)
		if reason == "" {
			var finding Finding

			var err error

			finding, reason, err = env.complete(ctx, written)
			if err != nil {
				return Result{}, err
			}

			if reason == "" {
				result.Findings = append(result.Findings, finding)
				for _, a := range adjustments {
					result.Adjusted[a]++
				}

				continue
			}
		}

		result.Dropped[reason]++
	}

	// Ids are given only once the whole output is read, so that a failed
	// read does not use up ids.
	for i := range result.Findings {
		result.Findings[i].ID = env.IDs.Next()
	}

	return result, nil
}

// rawFinding keeps each field raw, so that a field of the wrong type is
// handled by its own rule instead of failing the whole finding.
type rawFinding struct {
	Title       json.RawMessage `json:"title"`
	Category    json.RawMessage `json:"category"`
	Severity    json.RawMessage `json:"severity"`
	Scenario    json.RawMessage `json:"scenario"`
	Evidence    json.RawMessage `json:"evidence"`
	DuplicateOf json.RawMessage `json:"duplicate_of"`
}

type rawScenario struct {
	Trigger  json.RawMessage `json:"trigger"`
	Expected json.RawMessage `json:"expected"`
	Actual   json.RawMessage `json:"actual"`
}

type rawEvidence struct {
	File  json.RawMessage `json:"file"`
	Lines json.RawMessage `json:"lines"`
	Side  json.RawMessage `json:"side"`
}

// decode applies the checks that need no file access.
func decode(item json.RawMessage, knownID func(string) bool) (Written, []Adjustment, DropReason) {
	var raw rawFinding
	if !isObject(item) || json.Unmarshal(item, &raw) != nil {
		return Written{}, nil, DropMalformed
	}

	var written Written

	var ok bool

	if written.Title, ok = text(raw.Title); !ok {
		return Written{}, nil, DropMissingTitle
	}

	if written.Severity, ok = enum(raw.Severity, severities); !ok {
		return Written{}, nil, DropInvalidSeverity
	}

	if written.Scenario, ok = scenario(raw.Scenario); !ok {
		return Written{}, nil, DropIncomplete
	}

	var reason DropReason
	if written.Evidence, reason = evidenceList(raw.Evidence); reason != "" {
		return Written{}, nil, reason
	}

	var adjustments []Adjustment

	if written.Category, ok = enum(raw.Category, categories); !ok {
		written.Category = CategoryOther
		adjustments = append(adjustments, AdjustCategoryReplaced)
	}

	if !isNull(raw.DuplicateOf) {
		id, isText := text(raw.DuplicateOf)
		if isText && knownID != nil && knownID(id) {
			written.DuplicateOf = &id
		} else {
			adjustments = append(adjustments, AdjustDuplicateIgnored)
		}
	}

	return written, adjustments, ""
}

func scenario(raw json.RawMessage) (Scenario, bool) {
	var fields rawScenario
	if !isObject(raw) || json.Unmarshal(raw, &fields) != nil {
		return Scenario{}, false
	}

	var s Scenario

	var ok [3]bool

	s.Trigger, ok[0] = text(fields.Trigger)
	s.Expected, ok[1] = text(fields.Expected)
	s.Actual, ok[2] = text(fields.Actual)

	return s, ok == [3]bool{true, true, true}
}

func evidenceList(raw json.RawMessage) ([]Evidence, DropReason) {
	if isNull(raw) {
		return nil, DropNoEvidence
	}

	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return nil, DropInvalidEvidence
	}

	if len(items) == 0 {
		return nil, DropNoEvidence
	}

	if len(items) > MaxEvidence {
		return nil, DropInvalidEvidence
	}

	list := make([]Evidence, 0, len(items))

	for _, item := range items {
		e, ok := evidence(item)
		if !ok {
			return nil, DropInvalidEvidence
		}

		list = append(list, e)
	}

	return list, ""
}

func evidence(item json.RawMessage) (Evidence, bool) {
	var raw rawEvidence
	if !isObject(item) || json.Unmarshal(item, &raw) != nil {
		return Evidence{}, false
	}

	var file string
	if json.Unmarshal(raw.File, &file) != nil {
		return Evidence{}, false
	}

	file, ok := localPath(file)
	if !ok {
		return Evidence{}, false
	}

	lines, ok := lineRange(raw.Lines)
	if !ok || lines.Len() > MaxEvidenceLines {
		return Evidence{}, false
	}

	side := SideNew
	if !isAbsent(raw.Side) {
		if side, ok = enum(raw.Side, sides); !ok {
			return Evidence{}, false
		}
	}

	return Evidence{File: file, Lines: lines, Side: side}, true
}

// localPath cleans a repository-relative, slash-separated path, and refuses
// any path that could leave the repository or enter a .git directory, at any
// depth (submodules have their own) and in any case (case-insensitive file
// systems). Git never tracks such paths, so no real citation is lost.
func localPath(p string) (string, bool) {
	if p == "" || strings.ContainsAny(p, "\x00\\") {
		return "", false
	}

	clean := path.Clean(p)
	if path.IsAbs(clean) || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}

	for segment := range strings.SplitSeq(clean, "/") {
		if strings.EqualFold(segment, ".git") {
			return "", false
		}
	}

	return clean, true
}

// lineRange accepts "42", "42-44" or the number 42.
func lineRange(raw json.RawMessage) (LineRange, bool) {
	var n int
	if json.Unmarshal(raw, &n) == nil && !isNull(raw) {
		return LineRange{Start: n, End: n}, n >= 1
	}

	var s string
	if json.Unmarshal(raw, &s) != nil {
		return LineRange{}, false
	}

	r, err := parseLineRange(s)

	return r, err == nil
}

// parseLineRange reads "42" or "42-44", with optional spaces around numbers.
func parseLineRange(s string) (LineRange, error) {
	startText, endText, isRange := strings.Cut(s, "-")

	start, ok := lineNumber(startText)
	end := start

	if ok && isRange {
		end, ok = lineNumber(endText)
	}

	if !ok || end < start {
		return LineRange{}, fmt.Errorf("%w: %q", errLineRange, s)
	}

	return LineRange{Start: start, End: end}, nil
}

func lineNumber(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" || strings.Trim(s, "0123456789") != "" {
		return 0, false
	}

	n, err := strconv.Atoi(s)

	return n, err == nil && n >= 1
}

// text decodes a string that is not blank once trimmed.
func text(raw json.RawMessage) (string, bool) {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return "", false
	}

	s = strings.TrimSpace(s)

	return s, s != ""
}

// enum decodes a string, trimmed and lowercased, that belongs to set.
func enum[T ~string](raw json.RawMessage, set map[T]bool) (T, bool) {
	s, ok := text(raw)
	v := T(strings.ToLower(s))

	return v, ok && set[v]
}

func isObject(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)

	return len(trimmed) > 0 && trimmed[0] == '{'
}

// isAbsent reports a missing, null or blank value.
func isAbsent(raw json.RawMessage) bool {
	var s string

	return isNull(raw) || (json.Unmarshal(raw, &s) == nil && strings.TrimSpace(s) == "")
}

func isNull(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)

	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

// complete reads the evidence, checks that one is in the diff, and fills in
// the fields computed by the orchestrator.
func (env Env) complete(ctx context.Context, written Written) (Finding, DropReason, error) {
	texts := make([]string, len(written.Evidence))
	origins := make([]Origin, len(written.Evidence))
	inDiff := false

	for i, e := range written.Evidence {
		lines, err := env.Source.Lines(ctx, e.Side, e.File, e.Lines)
		if errors.Is(err, ErrNotFound) || (err == nil && len(lines) != e.Lines.Len()) {
			return Finding{}, DropEvidenceNotFound, nil
		}

		if err != nil {
			return Finding{}, "", fmt.Errorf("read evidence %s:%s (%s): %w", e.File, e.Lines, e.Side, err)
		}

		texts[i] = strings.Join(lines, "\n")
		origins[i] = env.origin(e)

		if origins[i] == OriginDiff {
			inDiff = true
		}
	}

	if !inDiff {
		return Finding{}, DropNoEvidenceInDiff, nil
	}

	anchor, err := env.anchor(ctx, written.Evidence[0])
	if err != nil {
		return Finding{}, "", err
	}

	return Finding{
		Round:           env.Round,
		Written:         written,
		Anchor:          anchor,
		EvidenceText:    texts,
		EvidenceOrigin:  origins,
		Status:          StatusProposed,
		Flags:           []Flag{},
		PossiblyRelated: []string{},
		Merged:          []Written{},
		History:         []Change{},
	}, "", nil
}

func (env Env) origin(e Evidence) Origin {
	for line := e.Lines.Start; line <= e.Lines.End; line++ {
		if env.Diff.Changed(e.Side, e.File, line) {
			return OriginDiff
		}
	}

	if env.Provenance != nil {
		if origin, ok := env.Provenance.Origin(e.Side, e.File, e.Lines); ok {
			return origin
		}
	}

	return OriginExplored
}

func (env Env) anchor(ctx context.Context, first Evidence) (Anchor, error) {
	anchor := Anchor{File: first.File}
	if env.Symbols == nil {
		return anchor, nil
	}

	symbol, err := env.Symbols.Enclosing(ctx, first.Side, first.File, first.Lines.Start)
	if err != nil {
		return Anchor{}, fmt.Errorf("locate symbol of %s:%d (%s): %w", first.File, first.Lines.Start, first.Side, err)
	}

	if symbol != "" {
		anchor.Symbol = &symbol
	}

	return anchor, nil
}
