package config

import (
	"errors"
	"flag"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// credentials maps each provider to the variable holding its API key. API
// keys come from the environment only; nyw never stores or prints them.
var credentials = map[string]string{
	"anthropic": "ANTHROPIC_API_KEY",
}

// fromEnv reads the NYW_* variables. env holds "KEY=value" pairs, as
// os.Environ returns them. An unknown NYW_* variable is an error.
func fromEnv(env []string) ([]entry, error) {
	known := map[string]*setting{}

	for _, s := range settings {
		if s.env {
			known[s.envName()] = s
		}
	}

	var (
		entries []entry
		errs    []error
	)

	for _, pair := range env {
		name, text, _ := strings.Cut(pair, "=")
		if !strings.HasPrefix(name, "NYW_") {
			continue
		}

		s, ok := known[name]
		if !ok {
			errs = append(errs, fmt.Errorf("environment: unknown variable %s", name))

			continue
		}

		v, err := convertText(s, text)
		if err != nil {
			errs = append(errs, fmt.Errorf("environment: %s: %w", name, err))

			continue
		}

		entries = append(entries, entry{path: s.path, set: s, value: v, origin: Origin{Source: SourceEnv, Where: name}})
	}

	return entries, errors.Join(errs...)
}

// ciFromEnv tells whether the CI variable is set to a true value.
func ciFromEnv(env []string) bool {
	for _, pair := range env {
		if name, text, _ := strings.Cut(pair, "="); name == "CI" {
			ci, err := strconv.ParseBool(strings.TrimSpace(text))

			return err == nil && ci
		}
	}

	return false
}

func convertText(s *setting, text string) (any, error) {
	v, err := parseText(s.kind, text)
	if err != nil {
		return nil, err
	}

	if err := s.check(v); err != nil {
		return nil, err
	}

	return v, nil
}

// Flags holds the command-line flags that bear on the configuration.
type Flags struct {
	// ConfigPath is the repository configuration file (--config).
	ConfigPath string
	// CI forces the CI mode (--ci).
	CI     bool
	values map[*setting]string
	order  []*setting
}

// DefaultConfigPath is the repository configuration file.
const DefaultConfigPath = ".nyw.yaml"

// BindFlags adds --config, --ci and one flag per setting that has one.
func BindFlags(fs *flag.FlagSet) *Flags {
	f := &Flags{values: map[*setting]string{}}

	fs.StringVar(&f.ConfigPath, "config", DefaultConfigPath, "repository configuration `file`, relative to the repository root")
	fs.BoolVar(&f.CI, "ci", false, "read the repository configuration from the base branch, as in CI (also when CI=true)")

	for _, s := range settings {
		if s.flag == "" {
			continue
		}

		fs.Func(s.flag, s.help, func(text string) error {
			if _, err := convertText(s, text); err != nil {
				return err
			}

			if _, seen := f.values[s]; !seen {
				f.order = append(f.order, s)
			}

			f.values[s] = text

			return nil
		})
	}

	return f
}

func (f *Flags) entries() []entry {
	if f == nil {
		return nil
	}

	entries := make([]entry, 0, len(f.order))

	for _, s := range slices.Clone(f.order) {
		v, err := convertText(s, f.values[s])
		if err != nil { // already checked when the flag was parsed
			continue
		}

		entries = append(entries, entry{path: s.path, set: s, value: v, origin: Origin{Source: SourceFlag, Where: "--" + s.flag}})
	}

	return entries
}
