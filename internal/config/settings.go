// Package config loads the settings of a run from five kinds of sources and
// remembers where each value comes from (decision 18, docs/configuration.md).
//
// From strongest to weakest: command-line flags, NYW_* environment
// variables, the repository's .nyw.yaml, the files it extends, the user's
// ~/.nyw/config.yaml, and the defaults. An unknown or invalid key is an
// error wherever it appears. API keys are never read from a file.
package config

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// kind is the type of a setting's value.
type kind int

const (
	kindString kind = iota
	kindInt
	kindFloat
	kindDuration
	kindList // list of strings; appended across sources instead of replaced
)

// setting describes one configuration key.
type setting struct {
	// path is the key, one element per level; "*" matches any map key.
	path []string
	kind kind
	// def is the default value, or nil if the setting has none.
	def any
	// env tells whether a NYW_* variable may set it.
	env bool
	// flag is the command-line flag that sets it, if any.
	flag string
	// notInRepo forbids it in the repository file and the files it extends.
	notInRepo bool
	// check validates a converted value.
	check func(any) error
	help  string
}

// envName returns the variable that sets s: NYW_ and the key in upper case.
func (s *setting) envName() string {
	return "NYW_" + strings.ToUpper(strings.Join(s.path, "_"))
}

func positiveInt(v any) error {
	if v.(int) < 1 {
		return errors.New("must be at least 1")
	}

	return nil
}

func positiveFloat(v any) error {
	if f := v.(float64); f <= 0 {
		return errors.New("must be greater than 0")
	}

	return nil
}

func nonNegativeFloat(v any) error {
	if v.(float64) < 0 {
		return errors.New("must not be negative")
	}

	return nil
}

func positiveDuration(v any) error {
	if v.(time.Duration) <= 0 {
		return errors.New("must be greater than 0")
	}

	return nil
}

func nonBlank(v any) error {
	if strings.TrimSpace(v.(string)) == "" {
		return errors.New("must not be empty")
	}

	return nil
}

func oneOf(values ...string) func(any) error {
	return func(v any) error {
		if !slices.Contains(values, v.(string)) {
			return fmt.Errorf("must be one of %s", strings.Join(values, ", "))
		}

		return nil
	}
}

// pathRule checks one rule of the paths list (gitignore-like globs; the
// matching itself belongs to the diff reader).
func pathRules(v any) error {
	for _, rule := range v.([]string) {
		if strings.TrimSpace(strings.TrimPrefix(rule, "!")) == "" {
			return errors.New("a rule must not be empty")
		}

		if strings.ContainsRune(rule, 0) {
			return errors.New("a rule must not contain a NUL byte")
		}
	}

	return nil
}

// settings is the schema. Keep docs/configuration.md in step with it.
var settings = []*setting{
	{path: []string{"base"}, kind: kindString, def: "main", env: true, flag: "base", notInRepo: true, check: nonBlank, help: "branch or ref the change is compared with"},
	{path: []string{"max_tool_calls_per_agent"}, kind: kindInt, def: 15, env: true, check: positiveInt},
	{path: []string{"max_output_tokens"}, kind: kindInt, def: 2000, env: true, check: positiveInt},
	{path: []string{"max_total_tokens"}, kind: kindInt, def: 200_000, env: true, check: positiveInt},
	{path: []string{"max_total_usd"}, kind: kindFloat, def: 1.0, env: true, flag: "max-usd", check: positiveFloat, help: "hard budget of the run, in US dollars"},
	{path: []string{"max_blast_radius_tokens"}, kind: kindInt, env: true, check: positiveInt},
	{path: []string{"max_diff_lines"}, kind: kindInt, def: 1500, env: true, check: positiveInt},
	{path: []string{"timeout"}, kind: kindDuration, def: 10 * time.Minute, env: true, check: positiveDuration},
	{path: []string{"models", "reviewer", "provider"}, kind: kindString, def: "anthropic", env: true, check: oneOf("anthropic")},
	{path: []string{"models", "reviewer", "model"}, kind: kindString, env: true, check: nonBlank},
	{path: []string{"pricing", "*", "input"}, kind: kindFloat, check: nonNegativeFloat},
	{path: []string{"pricing", "*", "output"}, kind: kindFloat, check: nonNegativeFloat},
	{path: []string{"pricing", "*", "cache_read"}, kind: kindFloat, check: nonNegativeFloat},
	{path: []string{"paths"}, kind: kindList, check: pathRules},
}

// lookup finds the setting at path, or reports whether path is a section
// that holds settings.
func lookup(path []string) (s *setting, section bool) {
	for _, candidate := range settings {
		switch {
		case matches(candidate.path, path):
			return candidate, false
		case len(path) < len(candidate.path) && matches(candidate.path[:len(path)], path):
			section = true
		}
	}

	return nil, section
}

func matches(pattern, path []string) bool {
	if len(pattern) != len(path) {
		return false
	}

	for i := range pattern {
		if pattern[i] != "*" && pattern[i] != path[i] {
			return false
		}
	}

	return true
}

// parseText converts the text of an environment variable or a flag.
func parseText(k kind, text string) (any, error) {
	text = strings.TrimSpace(text)

	switch k {
	case kindString:
		return text, nil
	case kindInt:
		n, err := strconv.ParseInt(text, 10, strconv.IntSize)
		if err != nil {
			return nil, errors.New("not a whole number")
		}

		return int(n), nil
	case kindFloat:
		f, err := strconv.ParseFloat(text, 64)
		if err != nil || f != f || f > 1e300 || f < -1e300 { // NaN or infinite
			return nil, errors.New("not a number")
		}

		return f, nil
	case kindDuration:
		d, err := time.ParseDuration(text)
		if err != nil {
			return nil, errors.New(`not a duration such as "90s" or "10m"`)
		}

		return d, nil
	case kindList:
		return nil, errors.New("a list can only be set in a file")
	}

	return nil, fmt.Errorf("unknown kind %d", k)
}

// keyString writes a path for people: models.reviewer.model, or
// pricing["gpt-4.1"].input when a map key contains a dot.
func keyString(path []string) string {
	var b strings.Builder

	for i, part := range path {
		switch {
		case strings.ContainsAny(part, ". \"[]") || part == "":
			b.WriteString("[" + strconv.Quote(part) + "]")
		case i > 0:
			b.WriteString("." + part)
		default:
			b.WriteString(part)
		}
	}

	return b.String()
}
