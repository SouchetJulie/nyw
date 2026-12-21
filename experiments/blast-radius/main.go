// Command blast-radius compares parser runtimes and methods for the blast
// radius of nyw (issue #1, ADR 14).
//
// Mode "parse" parses every file of one language at HEAD and reports syntax
// errors and time. Mode "diff" takes recent commits, extracts the changed
// symbols (innermost definition around each changed line), finds each name
// with "git grep -w", and keeps the hits that are code (not only in comments
// or strings). One JSON line per file or commit goes to stdout, a summary to
// stderr.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"
)

type options struct {
	mode, repo, lang, tool     string
	grepCache                  string
	commits, maxFiles, minName int
}

func main() {
	var o options
	flag.StringVar(&o.mode, "mode", "diff", "parse or diff")
	flag.StringVar(&o.repo, "repo", "", "path of the git repository to measure")
	flag.StringVar(&o.lang, "lang", "", "go, python, typescript, javascript, java or rust")
	flag.StringVar(&o.tool, "tool", "grep", "grep, or a runtime compiled in: gotreesitter, bonsai, gositter")
	flag.IntVar(&o.commits, "commits", 20, "diff: number of commits to sample")
	flag.IntVar(&o.maxFiles, "max-files", 50, "diff: skip commits that change more files of the language")
	flag.IntVar(&o.minName, "min-name", 3, "diff: skip usage search for shorter names")
	flag.StringVar(&o.grepCache, "grep-cache", "", "diff: directory where git grep hits are cached, shared by all tools")
	flag.Parse()
	if err := run(context.Background(), o); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, o options) error {
	if o.repo == "" || langs[o.lang] == nil {
		return fmt.Errorf("need -repo and -lang (go, python, typescript, javascript, java or rust)")
	}
	if o.grepCache != "" {
		if err := os.MkdirAll(o.grepCache, 0o750); err != nil {
			return fmt.Errorf("grep cache: %w", err)
		}
	}
	a, err := newAnalyzer(o.tool)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	switch o.mode {
	case "parse":
		return parseAll(ctx, a, o, enc)
	case "diff":
		return diffCommits(ctx, a, o, enc)
	}
	return fmt.Errorf("unknown mode %q", o.mode)
}

type parseResult struct {
	Path  string  `json:"path"`
	Bytes int     `json:"bytes"`
	MS    float64 `json:"ms"`
	Error string  `json:"error,omitempty"`
}

func parseAll(ctx context.Context, a Analyzer, o options, enc *json.Encoder) error {
	files, err := listFiles(ctx, o.repo, o.lang, "HEAD")
	if err != nil {
		return err
	}
	var errs, failed, bytes int
	var total, worst time.Duration
	for _, path := range files {
		src, err := showFile(ctx, o.repo, "HEAD", path)
		if err != nil {
			return err
		}
		res := parseResult{Path: path, Bytes: len(src)}
		f, d, err := a.Analyze(o.lang, src)
		total += d
		worst = max(worst, d)
		bytes += len(src)
		res.MS = ms(d)
		switch {
		case err != nil:
			failed++
			res.Error = "failed: " + err.Error()
		case f.parseErr() != "":
			errs++
			res.Error = f.parseErr()
		}
		if res.Error != "" {
			if err := enc.Encode(res); err != nil {
				return fmt.Errorf("write result: %w", err)
			}
		}
	}
	fmt.Fprintf(os.Stderr, "parse %s %s %s: %d files, %.1f MB, %d with syntax errors, %d failed, total %.0f ms, slowest %.0f ms\n",
		a.Name(), o.lang, o.repo, len(files), float64(bytes)/1e6, errs, failed, ms(total), ms(worst))
	return nil
}

type symbolResult struct {
	Def
	Path     string `json:"path"`
	GrepHits int    `json:"grep_hits"`
	Kept     []Hit  `json:"kept,omitempty"`
	Dropped  []Hit  `json:"dropped,omitempty"`
}

type commitResult struct {
	Tool        string         `json:"tool"`
	Lang        string         `json:"lang"`
	Commit      string         `json:"commit"`
	Files       int            `json:"files"`
	Symbols     []symbolResult `json:"symbols"`
	ParseErrors []string       `json:"parse_errors,omitempty"`
	AnalyzeMS   float64        `json:"analyze_ms"`
	GrepMS      float64        `json:"grep_ms"`
}

func diffCommits(ctx context.Context, a Analyzer, o options, enc *json.Encoder) error {
	commits, err := sampleCommits(ctx, o.repo, o.lang, o.commits, o.maxFiles)
	if err != nil {
		return err
	}
	var files, symbols, hits, kept, perrs int
	var analyze, grep float64
	for _, c := range commits {
		res, err := measure(ctx, a, o, c)
		if err != nil {
			return fmt.Errorf("commit %s: %w", c.sha, err)
		}
		if err := enc.Encode(res); err != nil {
			return fmt.Errorf("write result: %w", err)
		}
		files += res.Files
		symbols += len(res.Symbols)
		perrs += len(res.ParseErrors)
		analyze += res.AnalyzeMS
		grep += res.GrepMS
		for _, s := range res.Symbols {
			hits += s.GrepHits
			kept += len(s.Kept)
		}
	}
	fmt.Fprintf(os.Stderr, "diff %s %s %s: %d commits, %d files, %d symbols, %d grep hits, %d kept, %d parse errors, analyze %.0f ms, grep %.0f ms\n",
		a.Name(), o.lang, o.repo, len(commits), files, symbols, hits, kept, perrs, analyze, grep)
	return nil
}

func measure(ctx context.Context, a Analyzer, o options, c sampleCommit) (commitResult, error) {
	res := commitResult{Tool: a.Name(), Lang: o.lang, Commit: c.sha, Files: len(c.files)}
	cache := map[string]fileInfo{}
	analyze := func(path string) (fileInfo, error) {
		if f, ok := cache[path]; ok {
			return f, nil
		}
		src, err := showFile(ctx, o.repo, c.sha, path)
		if err != nil {
			return nil, err
		}
		f, d, err := a.Analyze(o.lang, src)
		res.AnalyzeMS += ms(d)
		if err != nil {
			res.ParseErrors = append(res.ParseErrors, path+": "+err.Error())
			f = grepFile(nil) // keeps every hit
		} else if e := f.parseErr(); e != "" {
			res.ParseErrors = append(res.ParseErrors, path+": "+e)
		}
		cache[path] = f
		return f, nil
	}

	// 1. Changed symbols: innermost definition around each changed line.
	// One symbol per name and file: a name changed in two files is two symbols.
	seen := map[string]bool{}
	for _, fc := range c.files {
		f, err := analyze(fc.path)
		if err != nil {
			return res, err
		}
		for _, d := range innermost(f.defs(), fc.ranges) {
			if key := fc.path + "\x00" + d.Name; !seen[key] {
				seen[key] = true
				res.Symbols = append(res.Symbols, symbolResult{Def: d, Path: fc.path})
			}
		}
	}

	// 2. Usages by name at one hop, then drop the hits in comments and strings.
	for i := range res.Symbols {
		s := &res.Symbols[i]
		if len(s.Name) < o.minName {
			continue
		}
		t0 := time.Now()
		hits, err := grepWordCached(ctx, o.grepCache, o.repo, o.lang, c.sha, s.Name)
		res.GrepMS += ms(time.Since(t0))
		if err != nil {
			return res, err
		}
		for _, h := range hits {
			if h.Path == s.Path && h.Line >= s.Start && h.Line <= s.End {
				continue // inside the definition itself
			}
			s.GrepHits++
			f, err := analyze(h.Path)
			if err != nil {
				return res, err
			}
			if f.isCode(h.Line, s.Name) {
				s.Kept = append(s.Kept, h)
			} else {
				s.Dropped = append(s.Dropped, h)
			}
		}
	}
	return res, nil
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
