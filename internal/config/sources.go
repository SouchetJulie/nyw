package config

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ExecGit reads files on a ref with the git command, in the repository at Dir.
type ExecGit struct {
	Dir string
}

// ReadFile implements Git.
func (g ExecGit) ReadFile(ctx context.Context, ref, name string) ([]byte, error) {
	if ref == "" || strings.HasPrefix(ref, "-") || strings.ContainsAny(ref, " \t\n\x00:") {
		return nil, fmt.Errorf("invalid ref %q", ref)
	}

	if _, err := g.run(ctx, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}"); err != nil {
		return nil, fmt.Errorf("ref %q not found; in CI, fetch it (e.g. fetch-depth: 0): %w", ref, err)
	}

	// One entry "<mode> <type> <object>\t<path>\x00" if the path exists; -z
	// keeps the path as is instead of quoting non-ASCII characters.
	listed, err := g.run(ctx, "ls-tree", "-z", "--end-of-options", ref, "--", name)
	if err != nil {
		return nil, err
	}

	meta, listedName, _ := strings.Cut(strings.TrimSuffix(string(listed), "\x00"), "\t")

	fields := strings.Fields(meta)
	if listedName != name || len(fields) != 3 || fields[1] != "blob" {
		return nil, ErrNotExist // missing, a directory or a submodule
	}

	if fields[0] == "120000" {
		return nil, fmt.Errorf("%s: symbolic links are not followed", name)
	}

	return g.run(ctx, "cat-file", "blob", ref+":"+name)
}

func (g ExecGit) run(ctx context.Context, args ...string) ([]byte, error) {
	var stdout, stderr bytes.Buffer

	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // fixed command; ref and path are checked and passed after --end-of-options or --
	cmd.Dir = g.Dir
	cmd.Stdout = &limitedWriter{w: &stdout, left: MaxFileSize + 1}
	cmd.Stderr = &limitedWriter{w: &stderr, left: 4 << 10}

	if err := cmd.Run(); err != nil {
		if detail := strings.TrimSpace(stderr.String()); detail != "" {
			return nil, fmt.Errorf("git %s: %w: %s", args[0], err, detail)
		}

		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}

	return stdout.Bytes(), nil
}

// limitedWriter keeps the first bytes and drops the rest.
type limitedWriter struct {
	w    io.Writer
	left int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	n := len(p)
	if len(p) > l.left {
		p = p[:l.left]
	}

	l.left -= len(p)

	if _, err := l.w.Write(p); err != nil {
		return 0, fmt.Errorf("buffer: %w", err)
	}

	return n, nil
}

// HTTPFetcher downloads extended files over HTTPS, checks their digest and
// keeps them in CacheDir, so that later runs need no network.
type HTTPFetcher struct {
	Client *http.Client
	// CacheDir holds verified files, named by digest; empty disables it.
	CacheDir string
}

// FetchTimeout bounds one download.
const FetchTimeout = 30 * time.Second

// Fetch implements Fetcher.
func (h HTTPFetcher) Fetch(ctx context.Context, rawURL, digest string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil, fmt.Errorf("%s: only https URLs without credentials are allowed", redactURL(rawURL))
	}

	cached := ""
	if h.CacheDir != "" {
		cached = filepath.Join(h.CacheDir, digest+".yaml")
		if data, err := os.ReadFile(cached); err == nil && hexSHA256(data) == digest { //nolint:gosec // name built from a checked hex digest
			return data, nil
		}
	}

	data, err := h.download(ctx, u)
	if err != nil {
		return nil, err
	}

	if got := hexSHA256(data); got != digest {
		return nil, fmt.Errorf("%s: sha256 is %s, want %s", redactURL(rawURL), got, digest)
	}

	if cached != "" {
		writeCache(cached, data) // best effort: the next run downloads again
	}

	return data, nil
}

func (h HTTPFetcher) download(ctx context.Context, u *url.URL) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, FetchTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", redactURL(u.String()), err)
	}

	client := h.Client
	if client == nil {
		client = http.DefaultClient
	}

	resp, err := client.Do(req)
	if err != nil {
		// A *url.Error repeats the full URL, query included: keep its cause only.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}

		return nil, fmt.Errorf("%s: %w", redactURL(u.String()), err)
	}

	defer func() { _ = resp.Body.Close() }() // read-only

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", redactURL(u.String()), resp.Status)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxFileSize+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", redactURL(u.String()), err)
	}

	if len(data) > MaxFileSize {
		return nil, fmt.Errorf("%s: larger than %d bytes", redactURL(u.String()), MaxFileSize)
	}

	return data, nil
}

func writeCache(name string, data []byte) {
	if os.MkdirAll(filepath.Dir(name), 0o700) != nil {
		return
	}

	tmp, err := os.CreateTemp(filepath.Dir(name), ".download-*")
	if err != nil {
		return
	}

	_, werr := tmp.Write(data)
	cerr := tmp.Close()

	if werr != nil || cerr != nil || os.Rename(tmp.Name(), name) != nil {
		_ = os.Remove(tmp.Name()) // leftover temp file only
	}
}

func hexSHA256(data []byte) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}
