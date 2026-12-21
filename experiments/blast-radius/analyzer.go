package main

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Def is a definition found in a file. Lines are 1-based and inclusive.
type Def struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

// fileInfo is what an analyzer knows about one file.
type fileInfo interface {
	defs() []Def
	// isCode tells whether name, on that 1-based line, appears at least once
	// outside comments and strings.
	isCode(line int, name string) bool
	// parseErr is the first syntax error, or "" if none.
	parseErr() string
}

// Analyzer reads one file.
type Analyzer interface {
	Name() string
	Analyze(lang string, src []byte) (fileInfo, time.Duration, error)
}

func newAnalyzer(tool string) (Analyzer, error) {
	if tool == "grep" {
		return grepAnalyzer{}, nil
	}
	rt, err := newRuntime(tool)
	if err != nil {
		return nil, err
	}
	return treeAnalyzer{rt}, nil
}

// treeAnalyzer uses a parser runtime and the rules of defs.go.
type treeAnalyzer struct{ rt runtime }

func (a treeAnalyzer) Name() string { return a.rt.name() }

func (a treeAnalyzer) Analyze(lang string, src []byte) (fileInfo, time.Duration, error) {
	t0 := time.Now()
	root, err := a.rt.parse(lang, src)
	d := time.Since(t0)
	if err != nil {
		return nil, d, err
	}
	return &treeFile{lang: lang, src: src, root: root, lines: lineStarts(src)}, d, nil
}

type treeFile struct {
	lang  string
	src   []byte
	root  *cnode
	lines []int
	cache []Def
}

func (f *treeFile) defs() []Def {
	if f.cache == nil {
		f.cache = treeDefs(f.lang, f.root, f.src)
	}
	return f.cache
}

func (f *treeFile) isCode(line int, name string) bool {
	if line < 1 || line > len(f.lines) {
		return true
	}
	start := f.lines[line-1]
	end := len(f.src)
	if line < len(f.lines) {
		end = f.lines[line]
	}
	offs := wordOffsets(f.src[start:end], name)
	if len(offs) == 0 {
		return true // git grep and we disagree on words: keep the hit
	}
	for _, o := range offs {
		// Offsets fit in uint32: tree-sitter itself limits files to 4 GiB.
		p := uint32(start + o)                                 //nolint:gosec // G115: see above
		if !nonCode(deepest(f.root, p, p+uint32(len(name)))) { //nolint:gosec // G115: see above
			return true
		}
	}
	return false
}

func (f *treeFile) parseErr() string {
	if e := firstError(f.root); e != nil {
		return fmt.Sprintf("%s at line %d", e.kind, e.startRow+1)
	}
	return ""
}

// langs maps a language to the file extensions it covers.
var langs = map[string][]string{
	"go":         {".go"},
	"python":     {".py"},
	"typescript": {".ts", ".mts", ".cts"},
	"javascript": {".js", ".mjs", ".cjs"},
	"java":       {".java"},
	"rust":       {".rs"},
}

func langPathspecs(lang string) []string {
	var specs []string
	for _, ext := range langs[lang] {
		specs = append(specs, "*"+ext)
	}
	return specs
}

func hasLangExt(lang, path string) bool {
	return slices.ContainsFunc(langs[lang], func(ext string) bool { return strings.HasSuffix(path, ext) })
}
