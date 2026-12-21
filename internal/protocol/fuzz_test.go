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

// anyRepo has every file, 100 lines long on both sides, and every third line
// changed, so that fuzzed input can reach the end of Parse.
type anyRepo struct{}

func (anyRepo) Lines(_ context.Context, side Side, file string, lines LineRange) ([]string, error) {
	if lines.Start < 1 || lines.End > 100 || lines.End < lines.Start {
		return nil, ErrNotFound
	}

	out := make([]string, 0, lines.Len())
	for i := lines.Start; i <= lines.End; i++ {
		out = append(out, fmt.Sprintf("%s %s %d", side, file, i))
	}

	return out, nil
}

func (anyRepo) Changed(_ Side, _ string, line int) bool {
	return line%3 == 0
}

func (anyRepo) Enclosing(_ context.Context, _ Side, file string, line int) (string, error) {
	return fmt.Sprintf("%s#%d", file, line/10), nil
}

func (anyRepo) Origin(_ Side, _ string, lines LineRange) (Origin, bool) {
	return OriginCall, lines.Start%2 == 0
}

func FuzzParse(f *testing.F) {
	example, err := json.Marshal([]any{validFinding()})
	if err != nil {
		f.Fatal(err)
	}

	for _, seed := range []string{
		string(example),
		`[]`,
		`null`,
		`[{"title":"t","severity":"minor","scenario":{"trigger":"a","expected":"b","actual":"c"},"evidence":[{"file":"a.go","lines":"3"}]}]`,
		`[{"title":"t","severity":"MINOR","category":7,"duplicate_of":"F1","scenario":{"trigger":"a","expected":"b","actual":"c"},"evidence":[{"file":"../a.go","lines":2},{"file":"b","lines":"1-3","side":"old"}]}]`,
		`[{"evidence":[{"lines":"9223372036854775807-9223372036854775807"}]}]`,
		`[{"evidence":[{"file":"a","lines":"99999999999999999999"}]}]`,
		`[1, "x", [], {}, {"title": null}]`,
		`[{"title":"\u0000","scenario":{"trigger":{}}}]`,
	} {
		f.Add([]byte(seed))
	}

	f.Fuzz(func(t *testing.T, raw []byte) {
		repo := anyRepo{}
		env := Env{
			Round:      1,
			IDs:        &Sequence{},
			Source:     repo,
			Diff:       repo,
			Symbols:    repo,
			Provenance: repo,
			KnownID:    func(id string) bool { return id == "F1" },
		}

		result, err := Parse(context.Background(), raw, env)
		if err != nil {
			if !errors.Is(err, ErrMalformedOutput) {
				t.Fatalf("unexpected error: %v", err)
			}

			return
		}

		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			t.Fatalf("Parse accepted input that is not an array: %v", err)
		}

		dropped := 0
		for _, n := range result.Dropped {
			dropped += n
		}

		if len(result.Findings)+dropped != len(items) {
			t.Fatalf("%d kept + %d dropped != %d items", len(result.Findings), dropped, len(items))
		}

		for _, finding := range result.Findings {
			checkInvariants(t, finding)
		}
	})
}

func checkInvariants(t *testing.T, f Finding) {
	t.Helper()

	switch {
	case strings.TrimSpace(f.Title) == "" || f.Scenario.Trigger == "" || f.Scenario.Expected == "" || f.Scenario.Actual == "":
		t.Fatalf("empty text kept: %+v", f)
	case !severities[f.Severity] || !categories[f.Category]:
		t.Fatalf("value outside its set kept: %+v", f)
	case len(f.Evidence) == 0 || len(f.Evidence) > MaxEvidence || len(f.EvidenceText) != len(f.Evidence) || len(f.EvidenceOrigin) != len(f.Evidence):
		t.Fatalf("evidence, text and origins do not match: %+v", f)
	case f.Anchor.File != f.Evidence[0].File:
		t.Fatalf("anchor %q is not the first evidence %q", f.Anchor.File, f.Evidence[0].File)
	case f.DuplicateOf != nil && *f.DuplicateOf != "F1":
		t.Fatalf("unknown duplicate_of kept: %q", *f.DuplicateOf)
	}

	inDiff := false

	for _, e := range f.Evidence {
		if _, ok := localPath(e.File); !ok || e.File != strings.TrimPrefix(e.File, "./") {
			t.Fatalf("unsafe path kept: %q", e.File)
		}

		if e.Lines.Start < 1 || e.Lines.End < e.Lines.Start || e.Lines.Len() > MaxEvidenceLines || !sides[e.Side] {
			t.Fatalf("invalid citation kept: %+v", e)
		}
	}

	for _, origin := range f.EvidenceOrigin {
		inDiff = inDiff || origin == OriginDiff
	}

	if !inDiff {
		t.Fatalf("no evidence in the diff: %+v", f)
	}

	encoded, err := json.Marshal(f)
	if err != nil {
		t.Fatalf("finding does not encode: %v", err)
	}

	var decoded Finding
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("finding does not decode: %v\n%s", err, encoded)
	}

	if !reflect.DeepEqual(decoded, f) {
		t.Fatalf("finding changed in a JSON round trip:\n%+v\n%+v", f, decoded)
	}
}
