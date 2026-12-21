package config

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"
)

// Source is a kind of configuration source, from weakest to strongest.
type Source int

// Configuration sources, in order of precedence (each one overrides those
// before it).
const (
	SourceDefault Source = iota
	SourceUser
	SourceExtended
	SourceRepo
	SourceEnv
	SourceFlag
)

func (s Source) String() string {
	switch s {
	case SourceDefault:
		return "default"
	case SourceUser:
		return "user settings"
	case SourceExtended:
		return "extended file"
	case SourceRepo:
		return "repository file"
	case SourceEnv:
		return "environment"
	case SourceFlag:
		return "flag"
	}

	return "source " + strconv.Itoa(int(s))
}

// Origin tells where a value comes from.
type Origin struct {
	Source Source
	// Where locates the value: "--max-usd", "NYW_MAX_TOTAL_USD",
	// ".nyw.yaml@origin/main:4". Empty for defaults.
	Where string
}

func (o Origin) String() string {
	if o.Where == "" {
		return o.Source.String()
	}

	return o.Where
}

// Model names an LLM.
type Model struct {
	Provider string
	Model    string
}

// Price is a model's price in US dollars per million tokens.
type Price struct {
	Input     *float64
	Output    *float64
	CacheRead *float64
}

// Config is the effective configuration of a run.
type Config struct {
	Base                 string
	MaxToolCallsPerAgent int
	MaxOutputTokens      int
	MaxTotalTokens       int
	MaxTotalUSD          float64
	MaxBlastRadiusTokens *int // nil: not set yet (open question 1 of the roadmap)
	MaxDiffLines         int
	Timeout              time.Duration
	Reviewer             Model
	Pricing              map[string]Price
	Paths                []string
	// CI is true when the run reads its repository configuration from the
	// base branch (CI=true or --ci).
	CI     bool
	values []Value
}

// Value is one effective value, for display.
type Value struct {
	Key    string
	Value  any
	Origin Origin
}

// Values lists every effective value in schema order, then whether each
// provider credential is set (never its content).
func (c *Config) Values() []Value {
	return c.values
}

// entry is a value read from one source, before precedence applies.
type entry struct {
	path   []string
	set    *setting
	value  any
	origin Origin
}

// resolve applies precedence: for each key, the entry from the strongest
// source wins, and within one source the last one; lists are appended in
// order of precedence instead.
func resolve(entries []entry) (*Config, error) {
	type slot struct {
		path   []string
		set    *setting
		value  any
		origin Origin
		list   []Value
	}

	slots := map[string]*slot{}

	for _, s := range settings {
		if s.def != nil {
			slots[keyString(s.path)] = &slot{path: s.path, set: s, value: s.def, origin: Origin{Source: SourceDefault}}
		}
	}

	// Weakest source first, so that later entries win; the sort is stable,
	// so entries of one source keep their order.
	sorted := slices.Clone(entries)
	slices.SortStableFunc(sorted, func(a, b entry) int { return cmp.Compare(a.origin.Source, b.origin.Source) })

	for _, e := range sorted {
		key := keyString(e.path)

		current, ok := slots[key]
		if !ok {
			current = &slot{path: e.path, set: e.set}
			slots[key] = current
		}

		if e.set.kind == kindList {
			for _, item := range e.value.([]string) {
				current.list = append(current.list, Value{Key: key, Value: item, Origin: e.origin})
			}

			continue
		}

		current.value, current.origin = e.value, e.origin
	}

	cfg := &Config{Pricing: map[string]Price{}}

	keys := slices.Collect(maps.Keys(slots))
	slices.SortFunc(keys, func(a, b string) int {
		return cmp.Or(cmp.Compare(schemaIndex(slots[a].set), schemaIndex(slots[b].set)), cmp.Compare(a, b))
	})

	for _, key := range keys {
		s := slots[key]
		if s.set.kind == kindList {
			for _, v := range s.list {
				cfg.Paths = append(cfg.Paths, v.Value.(string))
			}

			cfg.values = append(cfg.values, s.list...)

			continue
		}

		if err := cfg.apply(s.path, s.value); err != nil {
			return nil, err
		}

		cfg.values = append(cfg.values, Value{Key: key, Value: s.value, Origin: s.origin})
	}

	return cfg, nil
}

// schemaIndex orders values as the schema does.
func schemaIndex(s *setting) int {
	return slices.Index(settings, s)
}

// apply stores a value in its typed field.
func (c *Config) apply(path []string, v any) error {
	switch keyString(path) {
	case "base":
		c.Base = v.(string)
	case "max_tool_calls_per_agent":
		c.MaxToolCallsPerAgent = v.(int)
	case "max_output_tokens":
		c.MaxOutputTokens = v.(int)
	case "max_total_tokens":
		c.MaxTotalTokens = v.(int)
	case "max_total_usd":
		c.MaxTotalUSD = v.(float64)
	case "max_blast_radius_tokens":
		n := v.(int)
		c.MaxBlastRadiusTokens = &n
	case "max_diff_lines":
		c.MaxDiffLines = v.(int)
	case "timeout":
		c.Timeout = v.(time.Duration)
	case "models.reviewer.provider":
		c.Reviewer.Provider = v.(string)
	case "models.reviewer.model":
		c.Reviewer.Model = v.(string)
	default:
		if len(path) == 3 && path[0] == "pricing" {
			price := c.Pricing[path[1]]
			f := v.(float64)

			switch path[2] {
			case "input":
				price.Input = &f
			case "output":
				price.Output = &f
			case "cache_read":
				price.CacheRead = &f
			}

			c.Pricing[path[1]] = price

			return nil
		}

		return fmt.Errorf("config: no field for %s", keyString(path))
	}

	return nil
}
