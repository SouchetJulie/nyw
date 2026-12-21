package config

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// ErrNotExist is returned by a Git when the ref has no such file.
var ErrNotExist = errors.New("file does not exist")

// Git reads files as they are on a ref.
type Git interface {
	// ReadFile returns the content of a repository-relative file at ref, or
	// an error wrapping ErrNotExist if the ref has no such file. An unknown
	// ref is an error.
	ReadFile(ctx context.Context, ref, path string) ([]byte, error)
}

// Fetcher downloads an extended file.
type Fetcher interface {
	// Fetch returns the content at rawURL, which must have the given hex
	// SHA-256 digest.
	Fetch(ctx context.Context, rawURL, sha256 string) ([]byte, error)
}

// Inputs is everything Load reads.
type Inputs struct {
	// Root is the repository root; relative paths are read from it.
	Root string
	// Flags holds the parsed command-line flags; nil means none.
	Flags *Flags
	// Env holds the environment, as os.Environ returns it.
	Env []string
	// Home is the user's home directory; empty means no user settings.
	Home string
	// Git reads files on the base branch in CI mode.
	Git Git
	// Fetch downloads extended URLs; nil refuses them.
	Fetch Fetcher
}

// UserFile is the user settings file, relative to the home directory.
const UserFile = ".nyw/config.yaml"

// Load reads every source and returns the effective configuration. All the
// errors found are returned together.
//
// In CI mode (CI=true or --ci), the repository file and the files it extends
// by relative path are read from the base branch, never from the working
// tree: a change under review cannot alter its own configuration.
func Load(ctx context.Context, in Inputs) (*Config, error) {
	var errs []error

	envEntries, err := fromEnv(in.Env)
	errs = append(errs, err)

	flagEntries := in.Flags.entries()
	ci := (in.Flags != nil && in.Flags.CI) || ciFromEnv(in.Env)

	user, err := loadUser(in.Home)
	errs = append(errs, err)

	base := effectiveBase(slices.Concat(user, envEntries, flagEntries))
	r := reader{in: in, ci: ci, base: base}

	repo, extended, err := r.repository(ctx)
	errs = append(errs, err)

	if err := errors.Join(errs...); err != nil {
		return nil, err
	}

	cfg, err := resolve(slices.Concat(user, extended, repo, envEntries, flagEntries))
	if err != nil {
		return nil, err
	}

	cfg.CI = ci
	cfg.values = append(cfg.values, credentialValues(in.Env)...)

	return cfg, nil
}

// effectiveBase picks the base among the sources that cannot come from the
// repository, which is read from the base itself in CI.
func effectiveBase(entries []entry) string {
	base := "main"

	for _, e := range entries { // weakest first
		if keyString(e.path) == "base" {
			base = e.value.(string)
		}
	}

	return base
}

func credentialValues(env []string) []Value {
	providers := make([]string, 0, len(credentials))
	for p := range credentials {
		providers = append(providers, p)
	}

	slices.Sort(providers)

	values := make([]Value, 0, len(providers))

	for _, p := range providers {
		name := credentials[p]
		state := "not set"

		for _, pair := range env {
			if k, v, _ := strings.Cut(pair, "="); k == name && v != "" {
				state = "set"
			}
		}

		values = append(values, Value{Key: name, Value: state, Origin: Origin{Source: SourceEnv, Where: "environment"}})
	}

	return values
}

func loadUser(home string) ([]entry, error) {
	if home == "" {
		return nil, nil
	}

	data, err := readDisk(filepath.Join(home, filepath.FromSlash(UserFile)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	f, err := decodeFile(data, "~/"+UserFile, SourceUser, false)

	return f.entries, err
}

type reader struct {
	in   Inputs
	ci   bool
	base string
}

// repository reads the repository file and the files it extends.
func (r reader) repository(ctx context.Context) (repo, extended []entry, err error) {
	name, explicit := DefaultConfigPath, false
	if r.in.Flags != nil && r.in.Flags.ConfigPath != "" {
		name, explicit = r.in.Flags.ConfigPath, r.in.Flags.ConfigPath != DefaultConfigPath
	}

	data, label, err := r.read(ctx, name)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrNotExist) {
		if explicit { // a typo must not silently drop the configuration
			return nil, nil, fmt.Errorf("--config: %w", err)
		}

		return nil, nil, nil // no repository file: defaults apply
	}

	if err != nil {
		return nil, nil, err
	}

	f, err := decodeFile(data, label, SourceRepo, true)
	if err != nil {
		return nil, nil, err
	}

	var errs []error

	for _, ref := range f.extends {
		entries, err := r.extend(ctx, ref, label)
		errs = append(errs, err)
		extended = append(extended, entries...)
	}

	return f.entries, extended, errors.Join(errs...)
}

func (r reader) extend(ctx context.Context, ref extendRef, from string) ([]entry, error) {
	var (
		data  []byte
		label string
		err   error
	)

	if ref.url != "" {
		label = redactURL(ref.url)

		if r.in.Fetch == nil {
			return nil, fmt.Errorf("%s:%d: extends: cannot download %s", from, ref.line, label)
		}

		data, err = r.in.Fetch.Fetch(ctx, ref.url, ref.sha256)
	} else {
		data, label, err = r.read(ctx, ref.path)
	}

	if err != nil {
		return nil, fmt.Errorf("%s:%d: extends: %w", from, ref.line, err)
	}

	f, err := decodeFile(data, label, SourceExtended, false)

	return f.entries, err
}

// read reads a file named in the configuration: an absolute path from disk,
// a relative one from the repository root, or from the base branch in CI.
func (r reader) read(ctx context.Context, name string) (data []byte, label string, err error) {
	if filepath.IsAbs(name) {
		data, err = readDisk(name)

		return data, name, err
	}

	rel, ok := repoPath(name)
	if !ok {
		return nil, name, fmt.Errorf("%s: must stay inside the repository", name)
	}

	if !r.ci {
		data, err = readRepoFile(filepath.Join(r.in.Root, filepath.FromSlash(rel)))

		return data, rel, err
	}

	label = rel + "@" + r.base

	if r.in.Git == nil {
		return nil, label, errors.New("CI mode needs git to read the base branch")
	}

	data, err = r.in.Git.ReadFile(ctx, r.base, rel)
	if err != nil {
		return nil, label, fmt.Errorf("%s: %w", label, err)
	}

	return data, label, nil
}

// repoPath cleans a slash-separated path relative to the repository root.
func repoPath(p string) (string, bool) {
	p = filepath.ToSlash(p)
	clean := path.Clean(p)

	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) {
		return "", false
	}

	return clean, true
}

// readRepoFile reads a repository file without following a symbolic link,
// as in CI where git hands out the link itself.
func readRepoFile(name string) ([]byte, error) {
	info, err := os.Lstat(name)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}

	if info.Mode()&fs.ModeSymlink != 0 {
		return nil, fmt.Errorf("%s: symbolic links are not followed", name)
	}

	return readDisk(name)
}

// readDisk reads at most MaxFileSize+1 bytes, so that decodeFile can refuse
// a larger file without reading it whole.
func readDisk(name string) ([]byte, error) {
	f, err := os.Open(name) //nolint:gosec // the path comes from the user's own flags or files
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}

	defer func() { _ = f.Close() }() // read-only: nothing to flush

	data, err := io.ReadAll(io.LimitReader(f, MaxFileSize+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}

	return data, nil
}

// redactURL drops the query and fragment, which may carry tokens.
func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "(invalid URL)"
	}

	u.User, u.RawQuery, u.Fragment = nil, "", ""

	return u.String()
}
