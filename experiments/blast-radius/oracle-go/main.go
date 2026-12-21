// Command oracle-go gives the exact references of the changed symbols found
// by blast-radius, using go/types. It reads the JSON lines of a "diff" run on
// stdin and writes one JSON line per symbol.
//
// Each commit is exported with "git archive" and loaded offline with its
// tests; the module dependencies must already be in the module cache.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/tools/go/packages"
)

type symbol struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

type commitIn struct {
	Commit  string   `json:"commit"`
	Symbols []symbol `json:"symbols"`
}

type ref struct {
	Path string `json:"path"`
	Line int    `json:"line"`
}

type result struct {
	Commit     string `json:"commit"`
	Name       string `json:"name"`
	Path       string `json:"path"`
	Start      int    `json:"start"`
	Found      bool   `json:"found"`
	Refs       []ref  `json:"refs"`
	LoadErrors int    `json:"load_errors"`
}

func main() {
	repo := flag.String("repo", "", "git repository")
	flag.Parse()
	if err := run(context.Background(), *repo); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, repo string) error {
	enc := json.NewEncoder(os.Stdout)
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1<<20), 1<<28)
	for sc.Scan() {
		var c commitIn
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			return fmt.Errorf("read input: %w", err)
		}
		if len(c.Symbols) == 0 {
			continue
		}
		results, err := oracle(ctx, repo, c)
		if err != nil {
			return fmt.Errorf("commit %s: %w", c.Commit, err)
		}
		for _, r := range results {
			if err := enc.Encode(r); err != nil {
				return fmt.Errorf("write: %w", err)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("read input: %w", err)
	}
	return nil
}

func oracle(ctx context.Context, repo string, c commitIn) ([]result, error) {
	dir, err := os.MkdirTemp("", "oracle-go-")
	if err != nil {
		return nil, fmt.Errorf("temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }() // best effort: a temporary directory
	// The values are passed as positional parameters, never inside the script.
	archive := exec.CommandContext(ctx, "sh", "-c", `git -C "$1" archive "$2" | tar -x -C "$3"`, "sh", repo, c.Commit, dir) //nolint:gosec // G204: see above
	if out, err := archive.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("export: %w: %s", err, out)
	}

	cfg := &packages.Config{
		Context: ctx,
		Mode:    packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo,
		Dir:     dir,
		Tests:   true,
		Env:     append(os.Environ(), "GOFLAGS=-mod=mod", "GOPROXY=off", "GOWORK=off"),
	}
	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		return nil, fmt.Errorf("load: %w", err)
	}
	loadErrors := 0
	packages.Visit(pkgs, nil, func(p *packages.Package) { loadErrors += len(p.Errors) })

	rel := func(pos token.Position) string {
		r, err := filepath.Rel(dir, pos.Filename)
		if err != nil || strings.HasPrefix(r, "..") {
			return ""
		}
		return filepath.ToSlash(r)
	}
	// Objects from test variants of a package are distinct: compare their
	// declaration position instead.
	key := func(fset *token.FileSet, obj types.Object) string {
		p := fset.Position(obj.Pos())
		return fmt.Sprintf("%s:%d:%d:%s", rel(p), p.Line, p.Column, obj.Name())
	}

	var out []result
	for _, s := range c.Symbols {
		r := result{Commit: c.Commit, Name: s.Name, Path: s.Path, Start: s.Start, LoadErrors: loadErrors, Refs: []ref{}}
		target := ""
		for _, p := range pkgs {
			if p.TypesInfo == nil || target != "" {
				continue
			}
			for id, obj := range p.TypesInfo.Defs {
				pos := p.Fset.Position(id.Pos())
				if obj != nil && id.Name == s.Name && rel(pos) == s.Path && pos.Line >= s.Start && pos.Line <= s.End {
					target = key(p.Fset, obj)
					break
				}
			}
		}
		if target != "" {
			r.Found = true
			seen := map[ref]bool{}
			for _, p := range pkgs {
				if p.TypesInfo == nil {
					continue
				}
				for id, obj := range p.TypesInfo.Uses {
					if obj == nil || key(p.Fset, obj) != target {
						continue
					}
					pos := p.Fset.Position(id.Pos())
					f := ref{rel(pos), pos.Line}
					if f.Path == "" || seen[f] || (f.Path == s.Path && f.Line >= s.Start && f.Line <= s.End) {
						continue
					}
					seen[f] = true
					r.Refs = append(r.Refs, f)
				}
			}
		}
		out = append(out, r)
	}
	return out, nil
}
