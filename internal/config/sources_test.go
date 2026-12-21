package config

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func gitRepo(t *testing.T) string {
	t.Helper()

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()

		cmd := exec.CommandContext(t.Context(), "git", args...) //nolint:gosec // fixed git commands of the test
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")

		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	run("init", "-q", "-b", "main")
	write(t, filepath.Join(dir, ".nyw.yaml"), "max_total_usd: 2\n")
	write(t, filepath.Join(dir, "sub", "policy.yaml"), "max_diff_lines: 3\n")
	write(t, filepath.Join(dir, "révisé.yaml"), "max_diff_lines: 4\n")

	if err := os.Symlink("révisé.yaml", filepath.Join(dir, "link.yaml")); err != nil {
		t.Skip("symbolic links not supported:", err)
	}

	run("add", ".")
	run("commit", "-q", "--no-gpg-sign", "-m", "base")
	// The working tree changes after the commit, as a change under review would.
	write(t, filepath.Join(dir, ".nyw.yaml"), "max_total_usd: 99\n")

	return dir
}

func TestExecGit(t *testing.T) {
	t.Parallel()

	g := ExecGit{Dir: gitRepo(t)}
	ctx := context.Background()

	got, err := g.ReadFile(ctx, "main", ".nyw.yaml")
	if err != nil || string(got) != "max_total_usd: 2\n" {
		t.Errorf("ReadFile = %q, %v; want the committed content", got, err)
	}

	if got, err := g.ReadFile(ctx, "main", "sub/policy.yaml"); err != nil || string(got) != "max_diff_lines: 3\n" {
		t.Errorf("ReadFile(sub/policy.yaml) = %q, %v", got, err)
	}

	if got, err := g.ReadFile(ctx, "main", "révisé.yaml"); err != nil || string(got) != "max_diff_lines: 4\n" {
		t.Errorf("ReadFile(révisé.yaml) = %q, %v; want the file despite its accents", got, err)
	}

	if _, err := g.ReadFile(ctx, "main", "link.yaml"); err == nil || !strings.Contains(err.Error(), "symbolic links") {
		t.Errorf("symbolic link: error = %v, want it refused", err)
	}

	if _, err := g.ReadFile(ctx, "main", "missing.yaml"); !errors.Is(err, ErrNotExist) {
		t.Errorf("missing file: error = %v, want ErrNotExist", err)
	}

	if _, err := g.ReadFile(ctx, "main", "sub"); !errors.Is(err, ErrNotExist) {
		t.Errorf("directory: error = %v, want ErrNotExist", err)
	}

	for _, ref := range []string{"nope", "", "--output=x", "main:x", "a b"} {
		if _, err := g.ReadFile(ctx, ref, ".nyw.yaml"); err == nil || errors.Is(err, ErrNotExist) {
			t.Errorf("ref %q: error = %v, want an invalid or unknown ref", ref, err)
		}
	}
}

func TestLoadWithGit(t *testing.T) {
	t.Parallel()

	dir := gitRepo(t)

	cfg, err := Load(context.Background(), Inputs{Root: dir, Env: []string{"CI=1"}, Git: ExecGit{Dir: dir}})
	if err != nil {
		t.Fatal(err)
	}

	if cfg.MaxTotalUSD != 2 {
		t.Errorf("max_total_usd = %v, want 2 from main, not 99 from the working tree", cfg.MaxTotalUSD)
	}
}

func TestHTTPFetcher(t *testing.T) {
	t.Parallel()

	const body = "max_total_usd: 3\n"

	var hits atomic.Int32

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)

		switch r.URL.Path {
		case "/policy.yaml":
			_, _ = fmt.Fprint(w, body)
		case "/huge.yaml":
			_, _ = w.Write([]byte(strings.Repeat("#", MaxFileSize+10)))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	digest := hexSHA256([]byte(body))
	f := HTTPFetcher{Client: srv.Client(), CacheDir: t.TempDir()}
	ctx := context.Background()

	got, err := f.Fetch(ctx, srv.URL+"/policy.yaml?token=abc", digest)
	if err != nil || string(got) != body {
		t.Fatalf("Fetch = %q, %v", got, err)
	}

	// The second fetch comes from the cache.
	if _, err := f.Fetch(ctx, srv.URL+"/policy.yaml", digest); err != nil || hits.Load() != 1 {
		t.Errorf("second Fetch: %v, %d requests; want the cache", err, hits.Load())
	}

	// Files are cached by digest: errors need a digest that is not cached.
	other := hexSHA256([]byte("other"))
	errorCases := map[string]struct{ url, digest, want string }{
		"wrong digest": {srv.URL + "/policy.yaml?token=abc", strings.Repeat("a", 64), "sha256 is"},
		"not found":    {srv.URL + "/missing.yaml", other, "404"},
		"too large":    {srv.URL + "/huge.yaml", other, "larger than"},
		"plain http":   {"http://example.com/a.yaml", other, "only https"},
		"credentials":  {"https://user:pass@example.com/a.yaml", other, "only https"},
		"unreachable":  {"https://127.0.0.1:1/a.yaml?token=abc", other, "127.0.0.1:1"},
	}

	for name, tc := range errorCases {
		_, err := f.Fetch(ctx, tc.url, tc.digest)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error = %v, want it to contain %q", name, err, tc.want)
		}

		if err != nil && (strings.Contains(err.Error(), "token=abc") || strings.Contains(err.Error(), "pass")) {
			t.Errorf("%s: error shows a secret: %v", name, err)
		}
	}
}
