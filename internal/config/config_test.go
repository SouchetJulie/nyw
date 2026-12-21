package config

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeGit serves files on refs from memory.
type fakeGit map[string]map[string]string // ref → path → content

func (g fakeGit) ReadFile(_ context.Context, ref, name string) ([]byte, error) {
	files, ok := g[ref]
	if !ok {
		return nil, fmt.Errorf("ref %q not found", ref)
	}

	content, ok := files[name]
	if !ok {
		return nil, ErrNotExist
	}

	return []byte(content), nil
}

// fakeFetcher serves URLs from memory and checks digests like HTTPFetcher.
type fakeFetcher map[string]string

func (f fakeFetcher) Fetch(_ context.Context, rawURL, digest string) ([]byte, error) {
	content, ok := f[rawURL]
	if !ok {
		return nil, fmt.Errorf("%s: 404 Not Found", rawURL)
	}

	if hexSHA256([]byte(content)) != digest {
		return nil, fmt.Errorf("%s: sha256 mismatch", rawURL)
	}

	return []byte(content), nil
}

// setup holds the sources of one test.
type setup struct {
	user  string
	repo  string
	files map[string]string // other repository files
	env   []string
	flags []string
	git   fakeGit
	urls  fakeFetcher
}

func (s setup) load(t *testing.T) (*Config, error) {
	t.Helper()

	home, root := t.TempDir(), t.TempDir()

	if s.user != "" {
		write(t, filepath.Join(home, UserFile), s.user)
	}

	if s.repo != "" {
		write(t, filepath.Join(root, DefaultConfigPath), s.repo)
	}

	for name, content := range s.files {
		write(t, filepath.Join(root, name), content)
	}

	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	flags := BindFlags(fs)

	if err := fs.Parse(s.flags); err != nil {
		return nil, fmt.Errorf("flags: %w", err)
	}

	return Load(context.Background(), Inputs{Root: root, Flags: flags, Env: s.env, Home: home, Git: s.git, Fetch: s.urls})
}

func write(t *testing.T, name, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func mustLoad(t *testing.T, s setup) *Config {
	t.Helper()

	cfg, err := s.load(t)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	return cfg
}

func originOf(t *testing.T, cfg *Config, key string) Origin {
	t.Helper()

	for _, v := range cfg.Values() {
		if v.Key == key {
			return v.Origin
		}
	}

	t.Fatalf("no value for %s", key)

	return Origin{}
}

func TestDefaults(t *testing.T) {
	t.Parallel()

	cfg := mustLoad(t, setup{})

	if cfg.Base != "main" || cfg.MaxTotalUSD != 1 || cfg.MaxTotalTokens != 200_000 || cfg.Timeout != 10*time.Minute ||
		cfg.Reviewer.Provider != "anthropic" || cfg.MaxBlastRadiusTokens != nil || cfg.CI {
		t.Errorf("defaults = %+v", cfg)
	}

	if o := originOf(t, cfg, "max_total_usd"); o.Source != SourceDefault {
		t.Errorf("origin = %v, want default", o)
	}
}

// TestPrecedence sets max_total_usd in every pair of sources: the stronger
// one must win.
func TestPrecedence(t *testing.T) {
	t.Parallel()

	const policyURL = "https://policy.example/nyw.yaml"

	policy := "max_total_usd: 3\n"
	set := map[Source]func(*setup){
		SourceUser: func(s *setup) { s.user = "max_total_usd: 2\n" },
		SourceExtended: func(s *setup) {
			s.urls = fakeFetcher{policyURL: policy}
			s.repo = fmt.Sprintf("extends:\n  - url: %s\n    sha256: %s\n", policyURL, hexSHA256([]byte(policy))) + s.repo
		},
		SourceRepo: func(s *setup) { s.repo += "max_total_usd: 4\n" },
		SourceEnv:  func(s *setup) { s.env = []string{"NYW_MAX_TOTAL_USD=5"} },
		SourceFlag: func(s *setup) { s.flags = []string{"--max-usd", "6"} },
	}
	want := map[Source]float64{SourceDefault: 1, SourceUser: 2, SourceExtended: 3, SourceRepo: 4, SourceEnv: 5, SourceFlag: 6}

	sources := []Source{SourceDefault, SourceUser, SourceExtended, SourceRepo, SourceEnv, SourceFlag}
	pairs := 0

	for i, weak := range sources {
		for _, strong := range sources[i+1:] {
			pairs++

			t.Run(weak.String()+" < "+strong.String(), func(t *testing.T) {
				t.Parallel()

				var s setup
				// Apply the repository file last, so that extends stays on top.
				for _, src := range []Source{weak, strong} {
					if apply := set[src]; apply != nil && src != SourceRepo {
						apply(&s)
					}
				}

				if weak == SourceRepo || strong == SourceRepo {
					set[SourceRepo](&s)
				}

				cfg := mustLoad(t, s)

				if cfg.MaxTotalUSD != want[strong] {
					t.Errorf("max_total_usd = %v, want %v", cfg.MaxTotalUSD, want[strong])
				}

				if o := originOf(t, cfg, "max_total_usd"); o.Source != strong {
					t.Errorf("origin = %v (%v), want %v", o, o.Source, strong)
				}
			})
		}
	}

	if pairs != 15 {
		t.Errorf("tested %d pairs, want 15", pairs)
	}
}

func TestOrigins(t *testing.T) {
	t.Parallel()

	cfg := mustLoad(t, setup{
		repo: "# budget\nmax_total_usd: 2.5\nmodels:\n  reviewer:\n    model: claude-x\n",
		env:  []string{"NYW_TIMEOUT=90s"},
	})

	for key, want := range map[string]string{
		"max_total_usd":            ".nyw.yaml:2",
		"models.reviewer.model":    ".nyw.yaml:5",
		"timeout":                  "NYW_TIMEOUT",
		"models.reviewer.provider": "default",
	} {
		if got := originOf(t, cfg, key).String(); got != want {
			t.Errorf("origin of %s = %q, want %q", key, got, want)
		}
	}

	if cfg.Timeout != 90*time.Second || cfg.Reviewer.Model != "claude-x" {
		t.Errorf("config = %+v", cfg)
	}
}

func TestErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		s    setup
		want []string
	}{
		{"unknown key", setup{repo: "max_budget: 3\n"}, []string{".nyw.yaml:1: max_budget: unknown key"}},
		{"unknown nested key", setup{repo: "models:\n  reviewer:\n    temperature: 1\n"}, []string{"models.reviewer.temperature: unknown key"}},
		{"unknown section", setup{repo: "models:\n  judge:\n    model: x\n"}, []string{"models.judge: unknown key"}},
		{"wrong type", setup{repo: "max_total_tokens: lots\n"}, []string{"max_total_tokens: not a whole number"}},
		{"float for an int", setup{repo: "max_diff_lines: 1.5\n"}, []string{"max_diff_lines: not a whole number"}},
		{"out of bounds", setup{repo: "max_total_usd: 0\n"}, []string{"max_total_usd: must be greater than 0"}},
		{"bad duration", setup{repo: "timeout: soon\n"}, []string{"timeout: not a duration"}},
		{"unknown provider", setup{repo: "models:\n  reviewer:\n    provider: other\n"}, []string{"must be one of anthropic"}},
		{"section as value", setup{repo: "models: anthropic\n"}, []string{"models: expected a mapping"}},
		{"duplicate key", setup{repo: "max_total_usd: 1\nmax_total_usd: 2\n"}, []string{"duplicate key"}},
		{"not a mapping", setup{repo: "- a\n- b\n"}, []string{"must be a mapping"}},
		{"several documents", setup{repo: "max_total_usd: 1\n---\nmax_total_usd: 2\n"}, []string{".nyw.yaml: only one YAML document is allowed"}},
		{"model name with a newline", setup{repo: "pricing:\n  \"a\\nmax_total_usd\": {input: 1}\n"}, []string{"must contain printable characters only"}},
		{"model name too long", setup{repo: "pricing:\n  " + strings.Repeat("m", MaxMapKeyLength+1) + ": {input: 1}\n"}, []string{"must have 1 to 100 characters"}},
		{"missing --config in CI", setup{flags: []string{"--ci", "--config", "typo.yaml"}, git: fakeGit{"main": {}}}, []string{"--config"}},
		{"alias", setup{repo: "pricing:\n  a: &p {input: 1}\n  b: *p\n"}, []string{"anchors and aliases are not allowed"}},
		{"too large", setup{repo: "# " + strings.Repeat("x", MaxFileSize) + "\n"}, []string{"larger than"}},
		{"base in repository", setup{repo: "base: develop\n"}, []string{"base: set it with a flag"}},
		{"base in extended file", setup{repo: "extends:\n  - path: policy.yaml\n", files: map[string]string{"policy.yaml": "base: x\n"}}, []string{"policy.yaml:1: base"}},
		{"API key in file", setup{repo: "api_key: abc\n"}, []string{"api_key: secrets are not allowed"}},
		{"nested token", setup{repo: "models:\n  reviewer:\n    token: abc\n"}, []string{"models.reviewer.token: secrets are not allowed"}},
		{"secret value", setup{repo: "models:\n  reviewer:\n    model: sk-ant-api03-abc\n"}, []string{"looks like a secret"}},
		{"secret in user file", setup{user: "anthropic_api_key: x\n"}, []string{"~/.nyw/config.yaml:1: anthropic_api_key: secrets"}},
		{"unknown variable", setup{env: []string{"NYW_MAX_USD=3"}}, []string{"unknown variable NYW_MAX_USD"}},
		{"invalid variable", setup{env: []string{"NYW_MAX_TOTAL_TOKENS=-1"}}, []string{"NYW_MAX_TOTAL_TOKENS: must be at least 1"}},
		{"list in variable", setup{env: []string{"NYW_PATHS=a"}}, []string{"unknown variable NYW_PATHS"}},
		{"invalid flag", setup{flags: []string{"--max-usd", "free"}}, []string{"not a number"}},
		{"missing --config", setup{flags: []string{"--config", "other.yaml"}}, []string{"--config"}},
		{"config outside repository", setup{flags: []string{"--config", "../x.yaml"}}, []string{"must stay inside the repository"}},
		{"empty path rule", setup{repo: "paths: ['**', '!']\n"}, []string{"paths: a rule must not be empty"}},
		{"paths not a list", setup{repo: "paths: '**'\n"}, []string{"paths: expected a list"}},
		{"several errors at once", setup{repo: "a: 1\nb: 2\n", env: []string{"NYW_C=1"}}, []string{"a: unknown key", "b: unknown key", "NYW_C"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := tt.s.load(t)
			if err == nil {
				t.Fatal("Load succeeded, want an error")
			}

			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err, want)
				}
			}
		})
	}
}

func TestSecretsNeverShown(t *testing.T) {
	t.Parallel()

	const secret = "sk-ant-api03-very-secret" //nolint:gosec // fake key, the test checks it is never shown

	cfg := mustLoad(t, setup{env: []string{"ANTHROPIC_API_KEY=" + secret}})

	var out bytes.Buffer
	if err := Show(&out, cfg); err != nil {
		t.Fatal(err)
	}

	if strings.Contains(out.String(), secret) || strings.Contains(out.String(), "very-secret") {
		t.Errorf("output shows the secret:\n%s", out.String())
	}

	if !strings.Contains(out.String(), "ANTHROPIC_API_KEY") || !strings.Contains(out.String(), `"set"`) {
		t.Errorf("output does not say the key is set:\n%s", out.String())
	}

	// An error about a secret in a file must not repeat it either.
	_, err := setup{repo: "models:\n  reviewer:\n    model: " + secret + "\n"}.load(t)
	if err == nil || strings.Contains(err.Error(), "very-secret") {
		t.Errorf("error = %v, want one without the secret", err)
	}
}

func TestShow(t *testing.T) {
	t.Parallel()

	cfg := mustLoad(t, setup{
		repo:  "paths: ['**', '!docs/**']\npricing:\n  gpt-4.1:\n    input: 2\n",
		flags: []string{"--max-usd", "2.5"},
	})

	var out bytes.Buffer
	if err := Show(&out, cfg); err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		"max_total_usd", "2.5", "(--max-usd)",
		`pricing["gpt-4.1"].input`, "(.nyw.yaml:4)",
		`"!docs/**"`, "(.nyw.yaml:1)",
		"timeout", "10m0s", "(default)",
		"ANTHROPIC_API_KEY", `"not set"`,
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output does not contain %q:\n%s", want, out.String())
		}
	}
}

func TestPathsAppend(t *testing.T) {
	t.Parallel()

	cfg := mustLoad(t, setup{
		user:  "paths: ['!*.tmp']\n",
		repo:  "extends:\n  - path: policy/nyw.yaml\npaths: ['docs/api/**']\n",
		files: map[string]string{"policy/nyw.yaml": "paths: ['**', '!docs/**']\n"},
	})

	want := []string{"!*.tmp", "**", "!docs/**", "docs/api/**"}
	if strings.Join(cfg.Paths, " ") != strings.Join(want, " ") {
		t.Errorf("paths = %q, want %q (weakest source first, so that the repository wins)", cfg.Paths, want)
	}
}

func TestExtends(t *testing.T) {
	t.Parallel()

	const policyURL = "https://policy.example/nyw.yaml?token=abc"

	policy := "max_total_usd: 3\nmax_diff_lines: 900\n"
	digest := hexSHA256([]byte(policy))

	t.Run("later file wins, repository wins over both", func(t *testing.T) {
		t.Parallel()

		cfg := mustLoad(t, setup{
			repo:  fmt.Sprintf("extends:\n  - url: %s\n    sha256: %s\n  - path: local.yaml\nmax_diff_lines: 100\n", policyURL, digest),
			files: map[string]string{"local.yaml": "max_total_usd: 4\n"},
			urls:  fakeFetcher{policyURL: policy},
		})

		if cfg.MaxTotalUSD != 4 || cfg.MaxDiffLines != 100 {
			t.Errorf("max_total_usd = %v, max_diff_lines = %v; want 4 and 100", cfg.MaxTotalUSD, cfg.MaxDiffLines)
		}

		if o := originOf(t, cfg, "max_total_usd").String(); o != "local.yaml:1" {
			t.Errorf("origin = %q", o)
		}
	})

	t.Run("URL origin hides the query", func(t *testing.T) {
		t.Parallel()

		cfg := mustLoad(t, setup{
			repo: fmt.Sprintf("extends:\n  - url: %s\n    sha256: %s\n", policyURL, digest),
			urls: fakeFetcher{policyURL: policy},
		})

		if o := originOf(t, cfg, "max_diff_lines").String(); o != "https://policy.example/nyw.yaml:2" {
			t.Errorf("origin = %q", o)
		}
	})

	errorCases := []struct {
		name string
		s    setup
		want string
	}{
		{"wrong digest", setup{
			repo: fmt.Sprintf("extends:\n  - url: %s\n    sha256: %s\n", policyURL, strings.Repeat("0", 64)),
			urls: fakeFetcher{policyURL: policy},
		}, "sha256"},
		{"missing digest", setup{repo: "extends:\n  - url: https://x.example/a.yaml\n"}, `"url" needs "sha256"`},
		{"both path and url", setup{repo: "extends:\n  - path: a.yaml\n    url: https://x.example/a.yaml\n"}, `either "path" or "url"`},
		{"digest with a path", setup{repo: "extends:\n  - path: a.yaml\n    sha256: " + digest + "\n"}, `"sha256" goes with "url" only`},
		{"unknown item key", setup{repo: "extends:\n  - file: a.yaml\n"}, "file: unknown key"},
		{"not a list", setup{repo: "extends: a.yaml\n"}, "extends: expected a list"},
		{"missing file", setup{repo: "extends:\n  - path: nope.yaml\n"}, ".nyw.yaml:2: extends:"},
		{"no cascade", setup{repo: "extends:\n  - path: a.yaml\n", files: map[string]string{"a.yaml": "extends:\n  - path: b.yaml\n"}}, "only the repository file may extend"},
		{"not in user file", setup{user: "extends:\n  - path: a.yaml\n"}, "only the repository file may extend"},
		{"outside repository", setup{repo: "extends:\n  - path: ../a.yaml\n"}, "must stay inside the repository"},
		{"errors of the extended file", setup{repo: "extends:\n  - path: a.yaml\n", files: map[string]string{"a.yaml": "nope: 1\n"}}, "a.yaml:1: nope: unknown key"},
	}

	for _, tt := range errorCases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := tt.s.load(t)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want it to contain %q", err, tt.want)
			}

			if err != nil && strings.Contains(err.Error(), "token=abc") {
				t.Errorf("error shows the URL query: %v", err)
			}
		})
	}
}

func TestCIMode(t *testing.T) {
	t.Parallel()

	git := fakeGit{
		"origin/main": {".nyw.yaml": "max_total_usd: 2\nextends:\n  - path: policy.yaml\n", "policy.yaml": "max_diff_lines: 300\n"},
		"empty":       {},
	}
	// The working tree is the change under review: it must be ignored.
	pr := setup{
		repo:  "max_total_usd: 99\nextends:\n  - path: policy.yaml\n",
		files: map[string]string{"policy.yaml": "max_diff_lines: 99999\n"},
		git:   git,
	}

	for name, enable := range map[string]func(*setup){
		"CI variable": func(s *setup) { s.env = []string{"CI=true", "NYW_BASE=origin/main"} },
		"--ci flag":   func(s *setup) { s.flags = []string{"--ci", "--base", "origin/main"} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s := pr
			enable(&s)

			cfg := mustLoad(t, s)

			if !cfg.CI || cfg.MaxTotalUSD != 2 || cfg.MaxDiffLines != 300 {
				t.Errorf("ci = %v, max_total_usd = %v, max_diff_lines = %v; want true, 2, 300", cfg.CI, cfg.MaxTotalUSD, cfg.MaxDiffLines)
			}

			if o := originOf(t, cfg, "max_total_usd").String(); o != ".nyw.yaml@origin/main:1" {
				t.Errorf("origin = %q", o)
			}
		})
	}

	t.Run("no file on the base", func(t *testing.T) {
		t.Parallel()

		s := pr
		s.flags = []string{"--ci", "--base", "empty"}

		if cfg := mustLoad(t, s); cfg.MaxTotalUSD != 1 {
			t.Errorf("max_total_usd = %v, want the default, not the change's 99", cfg.MaxTotalUSD)
		}
	})

	t.Run("unknown base", func(t *testing.T) {
		t.Parallel()

		s := pr
		s.flags = []string{"--ci", "--base", "nope"}

		if _, err := s.load(t); err == nil || !strings.Contains(err.Error(), `"nope" not found`) {
			t.Errorf("error = %v, want the unknown ref", err)
		}
	})

	t.Run("CI=false", func(t *testing.T) {
		t.Parallel()

		s := pr
		s.env = []string{"CI=false"}

		if cfg := mustLoad(t, s); cfg.CI || cfg.MaxTotalUSD != 99 {
			t.Errorf("ci = %v, max_total_usd = %v; want false, 99", cfg.CI, cfg.MaxTotalUSD)
		}
	})
}

func TestEmptyFiles(t *testing.T) {
	t.Parallel()

	for _, content := range []string{"\n", "# nothing yet\n", "---\n# still nothing\n", "~\n"} {
		cfg, err := setup{repo: content, user: content}.load(t)
		if err != nil || cfg.MaxTotalUSD != 1 {
			t.Errorf("%q: %v, want the defaults", content, err)
		}
	}
}

// TestPrecedenceOtherKeys checks keys that some sources cannot set.
func TestPrecedenceOtherKeys(t *testing.T) {
	t.Parallel()

	base := []struct {
		s      setup
		want   string
		source Source
	}{
		{setup{}, "main", SourceDefault},
		{setup{user: "base: u\n"}, "u", SourceUser},
		{setup{user: "base: u\n", env: []string{"NYW_BASE=e"}}, "e", SourceEnv},
		{setup{user: "base: u\n", flags: []string{"--base", "f"}}, "f", SourceFlag},
		{setup{env: []string{"NYW_BASE=e"}, flags: []string{"--base", "f"}}, "f", SourceFlag},
	}

	for _, tt := range base {
		cfg := mustLoad(t, tt.s)
		if cfg.Base != tt.want || originOf(t, cfg, "base").Source != tt.source {
			t.Errorf("base = %q from %v, want %q from %v", cfg.Base, originOf(t, cfg, "base").Source, tt.want, tt.source)
		}
	}

	// pricing merges key by key: the repository overrides input only.
	cfg := mustLoad(t, setup{
		user:  "pricing:\n  m: {input: 1, output: 2, cache_read: 3}\n",
		repo:  "extends:\n  - path: p.yaml\npricing:\n  m: {input: 7}\n",
		files: map[string]string{"p.yaml": "pricing:\n  m: {output: 5}\n"},
	})

	if p := cfg.Pricing["m"]; *p.Input != 7 || *p.Output != 5 || *p.CacheRead != 3 {
		t.Errorf("pricing = %v %v %v, want 7 5 3", *p.Input, *p.Output, *p.CacheRead)
	}
}

func TestCIAbsoluteExtends(t *testing.T) {
	t.Parallel()

	shared := filepath.Join(t.TempDir(), "policy.yaml")
	write(t, shared, "max_diff_lines: 42\n")

	cfg := mustLoad(t, setup{
		flags: []string{"--ci"},
		git:   fakeGit{"main": {".nyw.yaml": "extends:\n  - path: " + shared + "\n"}},
	})

	if cfg.MaxDiffLines != 42 || originOf(t, cfg, "max_diff_lines").String() != shared+":1" {
		t.Errorf("max_diff_lines = %d from %v, want 42 from the absolute file", cfg.MaxDiffLines, originOf(t, cfg, "max_diff_lines"))
	}
}

func TestSymlinkRefused(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	write(t, filepath.Join(root, "real.yaml"), "max_total_usd: 3\n")

	if err := os.Symlink("real.yaml", filepath.Join(root, DefaultConfigPath)); err != nil {
		t.Skip("symbolic links not supported:", err)
	}

	_, err := Load(context.Background(), Inputs{Root: root})
	if err == nil || !strings.Contains(err.Error(), "symbolic links are not followed") {
		t.Errorf("error = %v, want the symbolic link refused", err)
	}
}
