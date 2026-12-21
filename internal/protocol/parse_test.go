package protocol

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// fakeRepo is a change in memory: file contents per side, changed lines and
// enclosing symbols.
type fakeRepo struct {
	files   map[Side]map[string][]string
	changed map[Side]map[string]map[int]bool
	symbols map[string]string // "file:line" on the new side
	origins map[string]Origin // "file:lines" on the new side
	readErr error
}

func (r *fakeRepo) Lines(_ context.Context, side Side, file string, lines LineRange) ([]string, error) {
	if r.readErr != nil {
		return nil, r.readErr
	}

	content, ok := r.files[side][file]
	if !ok || lines.End > len(content) {
		return nil, fmt.Errorf("%s:%s: %w", file, lines, ErrNotFound)
	}

	return content[lines.Start-1 : lines.End], nil
}

func (r *fakeRepo) Changed(side Side, file string, line int) bool {
	return r.changed[side][file][line]
}

func (r *fakeRepo) Enclosing(_ context.Context, side Side, file string, line int) (string, error) {
	if side != SideNew {
		return "", nil
	}

	return r.symbols[fmt.Sprintf("%s:%d", file, line)], nil
}

func (r *fakeRepo) Origin(side Side, file string, lines LineRange) (Origin, bool) {
	origin, ok := r.origins[fmt.Sprintf("%s:%s", file, lines)]

	return origin, ok && side == SideNew
}

func numberedLines(file string, n int) []string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = fmt.Sprintf("%s %d", file, i+1)
	}

	return lines
}

// newRepo returns a change where report.go gains line 43 and loses its old
// line 30, and stats.go is unchanged.
func newRepo() *fakeRepo {
	return &fakeRepo{
		files: map[Side]map[string][]string{
			SideOld: {"report.go": numberedLines("old report.go", 50), "stats.go": numberedLines("stats.go", 20)},
			SideNew: {"report.go": numberedLines("report.go", 50), "stats.go": numberedLines("stats.go", 20)},
		},
		changed: map[Side]map[string]map[int]bool{
			SideOld: {"report.go": {30: true}},
			SideNew: {"report.go": {43: true}},
		},
		symbols: map[string]string{"report.go:42": "Render"},
		origins: map[string]Origin{"stats.go:11-13": OriginCall},
	}
}

func newEnv(repo *fakeRepo) Env {
	return Env{Round: 1, IDs: &Sequence{}, Source: repo, Diff: repo, Symbols: repo, Provenance: repo}
}

// validFinding is the example of docs/protocol.md.
func validFinding() map[string]any {
	return map[string]any{
		"title":    "Report shows -1 as a real average",
		"category": "api_contract",
		"severity": "important",
		"scenario": map[string]any{
			"trigger":  "Render() is called with no samples",
			"expected": `"no data" is displayed`,
			"actual":   `"Average: -1" is displayed`,
		},
		"evidence": []any{
			map[string]any{"file": "report.go", "lines": "42-44", "side": "new"},
			map[string]any{"file": "stats.go", "lines": "11-13", "side": "new"},
		},
		"duplicate_of": nil,
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()

	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}

	return raw
}

func parse(t *testing.T, env Env, findings ...any) Result {
	t.Helper()

	result, err := Parse(context.Background(), mustJSON(t, findings), env)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	return result
}

func TestParseCompletesValidFinding(t *testing.T) {
	t.Parallel()

	result := parse(t, newEnv(newRepo()), validFinding())

	if len(result.Findings) != 1 || len(result.Dropped) != 0 || len(result.Adjusted) != 0 {
		t.Fatalf("got %d findings, dropped %v, adjusted %v; want 1, none, none",
			len(result.Findings), result.Dropped, result.Adjusted)
	}

	symbol := "Render"
	want := Finding{
		ID:    "F1",
		Round: 1,
		Written: Written{
			Title:    "Report shows -1 as a real average",
			Category: CategoryAPIContract,
			Severity: SeverityImportant,
			Scenario: Scenario{
				Trigger:  "Render() is called with no samples",
				Expected: `"no data" is displayed`,
				Actual:   `"Average: -1" is displayed`,
			},
			Evidence: []Evidence{
				{File: "report.go", Lines: LineRange{Start: 42, End: 44}, Side: SideNew},
				{File: "stats.go", Lines: LineRange{Start: 11, End: 13}, Side: SideNew},
			},
		},
		Anchor:          Anchor{File: "report.go", Symbol: &symbol},
		EvidenceText:    []string{"report.go 42\nreport.go 43\nreport.go 44", "stats.go 11\nstats.go 12\nstats.go 13"},
		EvidenceOrigin:  []Origin{OriginDiff, OriginCall},
		Status:          StatusProposed,
		Flags:           []Flag{},
		PossiblyRelated: []string{},
		Merged:          []Written{},
		History:         []Change{},
	}

	if got := result.Findings[0]; !reflect.DeepEqual(got, want) {
		t.Errorf("finding =\n%+v\nwant\n%+v", got, want)
	}
}

func TestFindingJSON(t *testing.T) {
	t.Parallel()

	result := parse(t, newEnv(newRepo()), validFinding())
	got := string(mustJSON(t, result.Findings[0]))

	for _, want := range []string{
		`"id":"F1"`, `"title":"Report shows -1 as a real average"`, `"lines":"42-44"`,
		`"duplicate_of":null`, `"anchor":{"file":"report.go","symbol":"Render"}`,
		`"evidence_origin":["diff","call"]`, `"status":"proposed"`, `"flags":[]`,
		`"possibly_related":[]`, `"merged":[]`, `"fix":null`, `"history":[]`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("JSON %s\ndoes not contain %s", got, want)
		}
	}
}

// TestParseDrops covers every "Finding dropped" rule of docs/protocol.md.
func TestParseDrops(t *testing.T) {
	t.Parallel()

	setEvidence := func(evidence ...any) func(map[string]any) {
		return func(f map[string]any) { f["evidence"] = evidence }
	}
	cite := func(file, lines, side string) map[string]any {
		return map[string]any{"file": file, "lines": lines, "side": side}
	}

	tests := []struct {
		name   string
		mutate func(map[string]any)
		want   DropReason
	}{
		{"missing title", func(f map[string]any) { delete(f, "title") }, DropMissingTitle},
		{"blank title", func(f map[string]any) { f["title"] = "  \n" }, DropMissingTitle},
		{"title not a string", func(f map[string]any) { f["title"] = 42 }, DropMissingTitle},
		{"missing severity", func(f map[string]any) { delete(f, "severity") }, DropInvalidSeverity},
		{"unknown severity", func(f map[string]any) { f["severity"] = "critical" }, DropInvalidSeverity},
		{"severity not a string", func(f map[string]any) { f["severity"] = true }, DropInvalidSeverity},
		{"missing scenario", func(f map[string]any) { delete(f, "scenario") }, DropIncomplete},
		{"scenario not an object", func(f map[string]any) { f["scenario"] = "it breaks" }, DropIncomplete},
		{"empty trigger", func(f map[string]any) { f["scenario"].(map[string]any)["trigger"] = "" }, DropIncomplete},
		{"blank expected", func(f map[string]any) { f["scenario"].(map[string]any)["expected"] = " " }, DropIncomplete},
		{"missing actual", func(f map[string]any) { delete(f["scenario"].(map[string]any), "actual") }, DropIncomplete},
		{"missing evidence", func(f map[string]any) { delete(f, "evidence") }, DropNoEvidence},
		{"null evidence", func(f map[string]any) { f["evidence"] = nil }, DropNoEvidence},
		{"empty evidence", setEvidence(), DropNoEvidence},
		{"evidence not an array", func(f map[string]any) { f["evidence"] = "report.go:42" }, DropInvalidEvidence},
		{"citation not an object", setEvidence("report.go:42"), DropInvalidEvidence},
		{"missing file", setEvidence(map[string]any{"lines": "43"}), DropInvalidEvidence},
		{"absolute path", setEvidence(cite("/etc/passwd", "1", "new")), DropInvalidEvidence},
		{"path leaving the repository", setEvidence(cite("a/../../secret", "1", "new")), DropInvalidEvidence},
		{"backslash path", setEvidence(cite(`..\secret`, "1", "new")), DropInvalidEvidence},
		{"missing lines", setEvidence(map[string]any{"file": "report.go"}), DropInvalidEvidence},
		{"line zero", setEvidence(cite("report.go", "0", "new")), DropInvalidEvidence},
		{"reversed range", setEvidence(cite("report.go", "44-42", "new")), DropInvalidEvidence},
		{"open range", setEvidence(cite("report.go", "42-", "new")), DropInvalidEvidence},
		{"signed line", setEvidence(cite("report.go", "+43", "new")), DropInvalidEvidence},
		{"lines not a number", setEvidence(cite("report.go", "forty", "new")), DropInvalidEvidence},
		{"negative line number", setEvidence(map[string]any{"file": "report.go", "lines": -3}), DropInvalidEvidence},
		{"unknown side", setEvidence(cite("report.go", "43", "both")), DropInvalidEvidence},
		{"too many citations", func(f map[string]any) {
			citations := make([]any, MaxEvidence+1)
			for i := range citations {
				citations[i] = cite("report.go", "43", "new")
			}

			f["evidence"] = citations
		}, DropInvalidEvidence},
		{"citation too long", setEvidence(cite("report.go", "1-51", "new")), DropInvalidEvidence},
		{"one bad citation among good ones", func(f map[string]any) {
			f["evidence"] = append(f["evidence"].([]any), "oops")
		}, DropInvalidEvidence},
		{"missing file in repository", setEvidence(cite("nope.go", "1", "new")), DropEvidenceNotFound},
		{"lines past the end", setEvidence(cite("report.go", "49-51", "new")), DropEvidenceNotFound},
		{"one citation not found", func(f map[string]any) {
			f["evidence"] = append(f["evidence"].([]any), cite("stats.go", "99", "new"))
		}, DropEvidenceNotFound},
		{"no citation in the diff", setEvidence(cite("report.go", "40-42", "new"), cite("stats.go", "1", "new")), DropNoEvidenceInDiff},
		{"deleted line cited on the new side", setEvidence(cite("report.go", "30", "new")), DropNoEvidenceInDiff},
		{"added line cited on the old side", setEvidence(cite("report.go", "43", "old")), DropNoEvidenceInDiff},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			finding := validFinding()
			tt.mutate(finding)

			result := parse(t, newEnv(newRepo()), finding)

			if len(result.Findings) != 0 {
				t.Errorf("finding kept: %+v", result.Findings[0])
			}

			if want := map[DropReason]int{tt.want: 1}; !reflect.DeepEqual(result.Dropped, want) {
				t.Errorf("dropped = %v, want %v", result.Dropped, want)
			}
		})
	}
}

func TestParseDropsMalformedItems(t *testing.T) {
	t.Parallel()

	raw := `[42, "finding", null, [], {"title": {"nested": true}}]`

	result, err := Parse(context.Background(), []byte(raw), newEnv(newRepo()))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	want := map[DropReason]int{DropMalformed: 4, DropMissingTitle: 1}
	if !reflect.DeepEqual(result.Dropped, want) {
		t.Errorf("dropped = %v, want %v", result.Dropped, want)
	}
}

func TestParseAccepts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		mutate func(map[string]any)
		check  func(t *testing.T, f Finding)
	}{
		{
			name:   "severity in upper case",
			mutate: func(f map[string]any) { f["severity"] = " Minor " },
			check: func(t *testing.T, f Finding) {
				t.Helper()

				if f.Severity != SeverityMinor {
					t.Errorf("severity = %q, want %q", f.Severity, SeverityMinor)
				}
			},
		},
		{
			name: "single line, as a string or a number",
			mutate: func(f map[string]any) {
				f["evidence"] = []any{
					map[string]any{"file": "report.go", "lines": " 43 ", "side": "new"},
					map[string]any{"file": "./report.go", "lines": 43},
				}
			},
			check: func(t *testing.T, f Finding) {
				t.Helper()

				want := Evidence{File: "report.go", Lines: LineRange{Start: 43, End: 43}, Side: SideNew}
				if f.Evidence[0] != want || f.Evidence[1] != want {
					t.Errorf("evidence = %+v, want twice %+v", f.Evidence, want)
				}
			},
		},
		{
			name: "longest citation, blank side",
			mutate: func(f map[string]any) {
				f["evidence"] = []any{map[string]any{"file": "report.go", "lines": "1-50", "side": " "}}
			},
			check: func(t *testing.T, f Finding) {
				t.Helper()

				want := Evidence{File: "report.go", Lines: LineRange{Start: 1, End: MaxEvidenceLines}, Side: SideNew}
				if f.Evidence[0] != want {
					t.Errorf("evidence = %+v, want %+v", f.Evidence[0], want)
				}
			},
		},
		{
			name: "deleted line cited on the old side",
			mutate: func(f map[string]any) {
				f["evidence"] = []any{map[string]any{"file": "report.go", "lines": "29-30", "side": "OLD"}}
			},
			check: func(t *testing.T, f Finding) {
				t.Helper()

				if f.EvidenceText[0] != "old report.go 29\nold report.go 30" || f.EvidenceOrigin[0] != OriginDiff {
					t.Errorf("evidence text %q, origin %q", f.EvidenceText[0], f.EvidenceOrigin[0])
				}

				if f.Anchor.Symbol != nil {
					t.Errorf("anchor symbol = %q, want none", *f.Anchor.Symbol)
				}
			},
		},
		{
			name: "evidence outside the diff, in second place",
			mutate: func(f map[string]any) {
				f["evidence"] = []any{
					map[string]any{"file": "stats.go", "lines": "2"},
					map[string]any{"file": "report.go", "lines": "43"},
				}
			},
			check: func(t *testing.T, f Finding) {
				t.Helper()

				if want := []Origin{OriginExplored, OriginDiff}; !reflect.DeepEqual(f.EvidenceOrigin, want) {
					t.Errorf("origins = %v, want %v", f.EvidenceOrigin, want)
				}

				if f.Anchor.File != "stats.go" || f.Anchor.Symbol != nil {
					t.Errorf("anchor = %+v, want stats.go without symbol: the first evidence locates the bug", f.Anchor)
				}
			},
		},
		{
			name: "unknown keys and keys in another case",
			mutate: func(f map[string]any) {
				f["confidence"] = 0.9
				f["Title"] = f["title"]
				delete(f, "title")
			},
			check: func(t *testing.T, f Finding) {
				t.Helper()

				if f.Title != "Report shows -1 as a real average" {
					t.Errorf("title = %q", f.Title)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			finding := validFinding()
			tt.mutate(finding)

			result := parse(t, newEnv(newRepo()), finding)
			if len(result.Findings) != 1 {
				t.Fatalf("finding dropped: %v", result.Dropped)
			}

			tt.check(t, result.Findings[0])
		})
	}
}

// TestParseCategory covers "Replaced by other".
func TestParseCategory(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		category any
		want     Category
		replaced bool
	}{
		{name: "known", category: "concurrency", want: CategoryConcurrency},
		{name: "other", category: "other", want: CategoryOther},
		{name: "upper case", category: "Error_Handling", want: CategoryErrorHandling},
		{name: "unknown", category: "style", want: CategoryOther, replaced: true},
		{name: "not a string", category: 3, want: CategoryOther, replaced: true},
		{name: "missing", category: nil, want: CategoryOther, replaced: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			finding := validFinding()
			finding["category"] = tt.category

			result := parse(t, newEnv(newRepo()), finding)
			if len(result.Findings) != 1 {
				t.Fatalf("finding dropped: %v", result.Dropped)
			}

			if got := result.Findings[0].Category; got != tt.want {
				t.Errorf("category = %q, want %q", got, tt.want)
			}

			if got := result.Adjusted[AdjustCategoryReplaced] == 1; got != tt.replaced {
				t.Errorf("adjusted = %v, want replaced %v", result.Adjusted, tt.replaced)
			}
		})
	}
}

// TestParseDuplicateOf covers "Declaration ignored, finding kept".
func TestParseDuplicateOf(t *testing.T) {
	t.Parallel()

	known := func(id string) bool { return id == "F7" }

	tests := []struct {
		name    string
		value   any
		knownID func(string) bool
		want    string // "" for nil
		ignored bool
	}{
		{name: "null", value: nil, knownID: known},
		{name: "known id", value: "F7", knownID: known, want: "F7"},
		{name: "unknown id", value: "F8", knownID: known, ignored: true},
		{name: "not a string", value: 7, knownID: known, ignored: true},
		{name: "empty", value: "", knownID: known, ignored: true},
		{name: "no ledger", value: "F7", ignored: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			finding := validFinding()
			finding["duplicate_of"] = tt.value

			env := newEnv(newRepo())
			env.KnownID = tt.knownID

			result := parse(t, env, finding)
			if len(result.Findings) != 1 {
				t.Fatalf("finding dropped: %v", result.Dropped)
			}

			got := ""
			if d := result.Findings[0].DuplicateOf; d != nil {
				got = *d
			}

			if got != tt.want {
				t.Errorf("duplicate_of = %q, want %q", got, tt.want)
			}

			if ignored := result.Adjusted[AdjustDuplicateIgnored] == 1; ignored != tt.ignored {
				t.Errorf("adjusted = %v, want ignored %v", result.Adjusted, tt.ignored)
			}
		})
	}
}

func TestParseCountsPerReason(t *testing.T) {
	t.Parallel()

	noTitle := validFinding()
	delete(noTitle, "title")

	unknownCategory := validFinding()
	unknownCategory["category"] = "style"

	notInDiff := validFinding()
	notInDiff["evidence"] = []any{map[string]any{"file": "stats.go", "lines": "1"}}

	env := newEnv(newRepo())
	result := parse(t, env, validFinding(), noTitle, unknownCategory, noTitle, notInDiff, "junk")

	if len(result.Findings) != 2 || result.Findings[0].ID != "F1" || result.Findings[1].ID != "F2" {
		t.Fatalf("kept %+v, want F1 and F2", result.Findings)
	}

	wantDropped := map[DropReason]int{DropMissingTitle: 2, DropNoEvidenceInDiff: 1, DropMalformed: 1}
	if !reflect.DeepEqual(result.Dropped, wantDropped) {
		t.Errorf("dropped = %v, want %v", result.Dropped, wantDropped)
	}

	if want := map[Adjustment]int{AdjustCategoryReplaced: 1}; !reflect.DeepEqual(result.Adjusted, want) {
		t.Errorf("adjusted = %v, want %v", result.Adjusted, want)
	}

	// Ids stay unique across the rounds of a run.
	env.Round = 2
	next := parse(t, env, validFinding())

	if f := next.Findings[0]; f.ID != "F3" || f.Round != 2 {
		t.Errorf("next finding: id %q round %d, want F3 round 2", f.ID, f.Round)
	}
}

func TestParseWithoutOptionalHelpers(t *testing.T) {
	t.Parallel()

	repo := newRepo()
	result := parse(t, Env{Round: 1, IDs: &Sequence{}, Source: repo, Diff: repo}, validFinding())

	f := result.Findings[0]
	if f.Anchor.Symbol != nil {
		t.Errorf("anchor symbol = %q, want none without a SymbolLocator", *f.Anchor.Symbol)
	}

	if want := []Origin{OriginDiff, OriginExplored}; !reflect.DeepEqual(f.EvidenceOrigin, want) {
		t.Errorf("origins = %v, want %v without a Provenance", f.EvidenceOrigin, want)
	}
}

func TestParseErrors(t *testing.T) {
	t.Parallel()

	readErr := errors.New("disk on fire")
	brokenRepo := newRepo()
	brokenRepo.readErr = readErr

	tests := []struct {
		name string
		raw  string
		env  Env
		want error
	}{
		{name: "not JSON", raw: `findings: none`, env: newEnv(newRepo()), want: ErrMalformedOutput},
		{name: "object instead of array", raw: `{"findings": []}`, env: newEnv(newRepo()), want: ErrMalformedOutput},
		{name: "null", raw: `null`, env: newEnv(newRepo()), want: ErrMalformedOutput},
		{name: "trailing text", raw: `[] and more`, env: newEnv(newRepo()), want: ErrMalformedOutput},
		{name: "read failure", raw: string(mustJSON(t, []any{validFinding()})), env: newEnv(brokenRepo), want: readErr},
		{name: "missing source", raw: `[]`, env: Env{IDs: &Sequence{}, Diff: newRepo()}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := Parse(context.Background(), []byte(tt.raw), tt.env)
			if err == nil {
				t.Fatal("Parse succeeded, want an error")
			}

			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestParseEmptyArray(t *testing.T) {
	t.Parallel()

	result, err := Parse(context.Background(), []byte(" [ ] "), newEnv(newRepo()))
	if err != nil || len(result.Findings) != 0 || len(result.Dropped) != 0 {
		t.Errorf("got %+v, %v; want no finding and no error", result, err)
	}
}

// shortSource returns one line less than asked, breaking its contract.
type shortSource struct{ *fakeRepo }

func (s shortSource) Lines(ctx context.Context, side Side, file string, lines LineRange) ([]string, error) {
	got, err := s.fakeRepo.Lines(ctx, side, file, lines)

	return got[:len(got)-1], err
}

func TestParseDropsShortRead(t *testing.T) {
	t.Parallel()

	env := newEnv(newRepo())
	env.Source = shortSource{newRepo()}

	result := parse(t, env, validFinding())
	if want := map[DropReason]int{DropEvidenceNotFound: 1}; !reflect.DeepEqual(result.Dropped, want) {
		t.Errorf("dropped = %v, want %v", result.Dropped, want)
	}
}

func TestParseKeepsIDsOnFailure(t *testing.T) {
	t.Parallel()

	ids := &Sequence{}
	reads := 2 // the two citations of the first finding

	failing := newEnv(newRepo())
	failing.IDs = ids
	failing.Source = failAfter{left: &reads}

	// The first finding is valid, the second hits the read error.
	if _, err := Parse(context.Background(), mustJSON(t, []any{validFinding(), validFinding()}), failing); err == nil {
		t.Fatal("Parse succeeded, want the read error")
	}

	working := newEnv(newRepo())
	working.IDs = ids

	if got := parse(t, working, validFinding()).Findings[0].ID; got != "F1" {
		t.Errorf("id after a failed read = %q, want F1", got)
	}
}

// failAfter serves the first reads from a healthy repository, then fails.
type failAfter struct {
	left *int
}

func (f failAfter) Lines(ctx context.Context, side Side, file string, lines LineRange) ([]string, error) {
	if *f.left == 0 {
		return nil, errors.New("disk on fire")
	}

	*f.left--

	return newRepo().Lines(ctx, side, file, lines)
}

func TestLocalPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in, want string
		ok       bool
	}{
		{in: "report.go", want: "report.go", ok: true},
		{in: "./a//b/../c.go", want: "a/c.go", ok: true},
		{in: ".gitignore", want: ".gitignore", ok: true},
		{in: ".github/workflows/ci.yml", want: ".github/workflows/ci.yml", ok: true},
		{in: "src/.git.go", want: "src/.git.go", ok: true},
		{in: ""},
		{in: "."},
		{in: "/etc/passwd"},
		{in: "../secret"},
		{in: "a/../../secret"},
		{in: `a\b`},
		{in: "a\x00b"},
		{in: ".git/config"},
		{in: "vendor/lib/.git/config"},
		{in: ".GIT/config"},
		{in: "sub/.Git"},
	}

	for _, tt := range tests {
		got, ok := localPath(tt.in)
		if got != tt.want || ok != tt.ok {
			t.Errorf("localPath(%q) = %q, %v; want %q, %v", tt.in, got, ok, tt.want, tt.ok)
		}
	}
}

func TestLineRangeText(t *testing.T) {
	t.Parallel()

	for _, text := range []string{"42", "42-44", " 7 - 9 "} {
		var r LineRange
		if err := r.UnmarshalText([]byte(text)); err != nil {
			t.Errorf("UnmarshalText(%q): %v", text, err)

			continue
		}

		var back LineRange
		if err := back.UnmarshalText([]byte(r.String())); err != nil || back != r {
			t.Errorf("%q: round trip gave %+v, %v; want %+v", text, back, err, r)
		}
	}

	for _, text := range []string{"", "0", "4-2", "1-", "-1", "x", "1-2-3"} {
		var r LineRange
		if err := r.UnmarshalText([]byte(text)); err == nil {
			t.Errorf("UnmarshalText(%q) = %+v, want an error", text, r)
		}
	}
}

func TestFindingRoundTrip(t *testing.T) {
	t.Parallel()

	found := parse(t, newEnv(newRepo()), validFinding()).Findings[0]

	var loaded Finding
	if err := json.Unmarshal(mustJSON(t, found), &loaded); err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(loaded, found) {
		t.Errorf("loaded =\n%+v\nwant\n%+v", loaded, found)
	}
}
