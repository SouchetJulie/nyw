package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type lineRange struct{ start, end int }

// fileChange lists the changed lines of a file, on the new side of the diff.
type fileChange struct {
	path   string
	ranges []lineRange
}

// Hit is one git grep match.
type Hit struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

func git(ctx context.Context, repo string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", repo}, args...)...) //nolint:gosec // G204: arguments are passed to git as a list, never to a shell
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return out, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, stderr.String())
	}
	return out, nil
}

// sampleCommit is a commit chosen for the test, with its changed files.
type sampleCommit struct {
	sha   string
	files []fileChange
}

// sampleCommits walks the latest non-merge commits that change files of lang
// and keeps n of them, skipping those with more than maxFiles changed files
// and those that change exactly the same files as one already kept.
func sampleCommits(ctx context.Context, repo, lang string, n, maxFiles int) ([]sampleCommit, error) {
	args := append([]string{"rev-list", "--no-merges", "-n", strconv.Itoa(n * 20), "HEAD", "--"}, langPathspecs(lang)...)
	out, err := git(ctx, repo, args...)
	if err != nil {
		return nil, err
	}
	var kept []sampleCommit
	seen := map[string]bool{}
	for _, sha := range strings.Fields(string(out)) {
		if len(kept) == n {
			break
		}
		files, err := changedFiles(ctx, repo, lang, sha)
		if err != nil {
			return nil, err
		}
		if len(files) == 0 || len(files) > maxFiles {
			continue
		}
		paths := make([]string, len(files))
		for i, f := range files {
			paths[i] = f.path
		}
		key := strings.Join(paths, "\x00")
		if seen[key] {
			continue
		}
		seen[key] = true
		kept = append(kept, sampleCommit{sha: sha, files: files})
	}
	return kept, nil
}

// listFiles returns the files of lang at commit.
func listFiles(ctx context.Context, repo, lang, commit string) ([]string, error) {
	out, err := git(ctx, repo, "ls-tree", "-r", "-z", "--name-only", commit)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, p := range strings.Split(string(out), "\x00") {
		if p != "" && hasLangExt(lang, p) {
			files = append(files, p)
		}
	}
	return files, nil
}

// changedFiles parses "git diff -U0" between the commit and its first parent.
func changedFiles(ctx context.Context, repo, lang, commit string) ([]fileChange, error) {
	args := append([]string{"diff", "-U0", "--no-renames", "--no-color", commit + "^", commit, "--"}, langPathspecs(lang)...)
	out, err := git(ctx, repo, args...)
	if err != nil {
		return nil, err
	}
	var files []fileChange
	var cur *fileChange
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "+++ "):
			cur = nil
			if p, ok := strings.CutPrefix(line, "+++ b/"); ok && hasLangExt(lang, p) {
				files = append(files, fileChange{path: p})
				cur = &files[len(files)-1]
			}
		case strings.HasPrefix(line, "@@ ") && cur != nil:
			r, err := parseHunk(line)
			if err != nil {
				return nil, err
			}
			cur.ranges = append(cur.ranges, r)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read diff: %w", err)
	}
	return files, nil
}

// parseHunk reads the new side of "@@ -a,b +c,d @@". A pure deletion (d=0)
// becomes the single line c, so the definition around it still counts.
func parseHunk(line string) (lineRange, error) {
	fields := strings.Fields(line)
	if len(fields) < 3 || !strings.HasPrefix(fields[2], "+") {
		return lineRange{}, fmt.Errorf("bad hunk header %q", line)
	}
	startS, countS, hasCount := strings.Cut(fields[2][1:], ",")
	start, err := strconv.Atoi(startS)
	if err != nil {
		return lineRange{}, fmt.Errorf("bad hunk header %q: %w", line, err)
	}
	count := 1
	if hasCount {
		if count, err = strconv.Atoi(countS); err != nil {
			return lineRange{}, fmt.Errorf("bad hunk header %q: %w", line, err)
		}
	}
	if count == 0 {
		return lineRange{max(start, 1), max(start, 1)}, nil
	}
	return lineRange{start, start + count - 1}, nil
}

func showFile(ctx context.Context, repo, commit, path string) ([]byte, error) {
	return git(ctx, repo, "show", commit+":"+path)
}

// grepWord finds whole-word matches of name in the files of lang at commit.
func grepWord(ctx context.Context, repo, lang, commit, name string) ([]Hit, error) {
	args := append([]string{"grep", "-n", "-w", "-F", "-I", "-e", name, commit, "--"}, langPathspecs(lang)...)
	out, err := git(ctx, repo, args...)
	if err != nil {
		var exitErr *exec.ExitError
		if len(out) == 0 && errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return nil, nil // no match
		}
		return nil, err
	}
	var hits []Hit
	prefix := commit + ":"
	for l := range strings.SplitSeq(strings.TrimRight(string(out), "\n"), "\n") {
		rest := strings.TrimPrefix(l, prefix)
		path, rest, ok1 := strings.Cut(rest, ":")
		num, text, ok2 := strings.Cut(rest, ":")
		n, err := strconv.Atoi(num)
		if !ok1 || !ok2 || err != nil {
			continue
		}
		hits = append(hits, Hit{Path: path, Line: n, Text: strings.TrimSpace(text)})
	}
	return hits, nil
}

// grepWordCached is grepWord with a cache on disk, shared by all tools: the
// hits depend only on the repository, the commit, the language and the name.
// An empty dir disables the cache.
func grepWordCached(ctx context.Context, dir, repo, lang, commit, name string) ([]Hit, error) {
	if dir == "" {
		return grepWord(ctx, repo, lang, commit, name)
	}
	abs, err := filepath.Abs(repo)
	if err != nil {
		return nil, fmt.Errorf("grep cache: %w", err)
	}
	sum := sha256.Sum256([]byte(abs + "\x00" + lang + "\x00" + commit + "\x00" + name))
	file := filepath.Join(dir, hex.EncodeToString(sum[:])+".json")
	if b, err := os.ReadFile(file); err == nil { //nolint:gosec // G304: the name is a hash inside the cache directory
		var hits []Hit
		if err := json.Unmarshal(b, &hits); err == nil {
			return hits, nil
		}
	}
	hits, err := grepWord(ctx, repo, lang, commit, name)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(hits)
	if err != nil {
		return nil, fmt.Errorf("grep cache: %w", err)
	}
	// Write then rename, so that a reader never sees a partial file.
	tmp, err := os.CreateTemp(dir, "tmp-*")
	if err != nil {
		return nil, fmt.Errorf("grep cache: %w", err)
	}
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(tmp.Name()) // best effort: the error that matters is returned below
		return nil, fmt.Errorf("grep cache: %w", errors.Join(werr, cerr))
	}
	if err := os.Rename(tmp.Name(), file); err != nil {
		return nil, fmt.Errorf("grep cache: %w", err)
	}
	return hits, nil
}
