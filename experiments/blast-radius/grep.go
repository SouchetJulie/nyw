package main

import (
	"regexp"
	"strings"
	"time"
)

// grepAnalyzer is the baseline: definitions found by regular expressions,
// each running to the next one, and no filtering of usages.
type grepAnalyzer struct{}

type defPattern struct {
	kind string
	re   *regexp.Regexp
}

var jsPatterns = []defPattern{
	{"function", regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?function\s*\*?\s*([A-Za-z_$][\w$]*)`)},
	{"class", regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:abstract\s+)?class\s+([A-Za-z_$][\w$]*)`)},
	{"variable", regexp.MustCompile(`^(?:export\s+)?(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*[:=]`)},
}

var grepPatterns = map[string][]defPattern{
	"go": {
		{"function", regexp.MustCompile(`^func\s+(?:\([^)]*\)\s*)?([A-Za-z_]\w*)`)},
		{"type", regexp.MustCompile(`^\s*type\s+([A-Za-z_]\w*)`)},
		{"const", regexp.MustCompile(`^(?:const|var)\s+([A-Za-z_]\w*)`)},
	},
	"python": {
		{"function", regexp.MustCompile(`^\s*(?:async\s+)?def\s+([A-Za-z_]\w*)`)},
		{"class", regexp.MustCompile(`^\s*class\s+([A-Za-z_]\w*)`)},
	},
	"typescript": append([]defPattern{
		{"type", regexp.MustCompile(`^\s*(?:export\s+)?(?:declare\s+)?(?:interface|type|enum)\s+([A-Za-z_$][\w$]*)`)},
	}, jsPatterns...),
	"javascript": jsPatterns,
	"java": {
		{"type", regexp.MustCompile(`^\s*(?:(?:public|private|protected|static|final|abstract|sealed|non-sealed)\s+)*(?:class|interface|enum|record|@interface)\s+(\w+)`)},
		{"method", regexp.MustCompile(`^\s*(?:(?:public|private|protected|static|final|abstract|synchronized|native|default)\s+)*(?:<[^>]+>\s+)?[\w<>\[\],.?]+\s+(\w+)\s*\(`)},
	},
	"rust": {
		{"function", regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:const\s+)?(?:async\s+)?(?:unsafe\s+)?(?:extern\s+"[^"]*"\s+)?fn\s+(\w+)`)},
		{"type", regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:struct|enum|union|trait|type|const|static|mod)\s+(\w+)`)},
		{"macro", regexp.MustCompile(`^\s*macro_rules!\s+(\w+)`)},
	},
}

func (grepAnalyzer) Name() string { return "grep" }

func (grepAnalyzer) Analyze(lang string, src []byte) (fileInfo, time.Duration, error) {
	t0 := time.Now()
	lines := strings.Split(string(src), "\n")
	var defs []Def
	for i, line := range lines {
		for _, p := range grepPatterns[lang] {
			if m := p.re.FindStringSubmatch(line); m != nil {
				if n := len(defs); n > 0 {
					defs[n-1].End = i // line before this one, 1-based
				}
				defs = append(defs, Def{Name: m[1], Kind: p.kind, Start: i + 1, End: len(lines)})
				break
			}
		}
	}
	return grepFile(defs), time.Since(t0), nil
}

type grepFile []Def

func (f grepFile) defs() []Def           { return f }
func (grepFile) isCode(int, string) bool { return true }
func (grepFile) parseErr() string        { return "" }
