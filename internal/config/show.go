package config

import (
	"fmt"
	"io"
	"strconv"
	"text/tabwriter"
	"time"
)

// Show writes one line per effective value, with its origin. Credentials
// appear as "set" or "not set" only.
func Show(w io.Writer, cfg *Config) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)

	if _, err := fmt.Fprintf(tw, "ci mode\t%t\t\n", cfg.CI); err != nil {
		return fmt.Errorf("show config: %w", err)
	}

	for _, v := range cfg.Values() {
		if _, err := fmt.Fprintf(tw, "%s\t%s\t(%s)\n", v.Key, format(v.Value), v.Origin); err != nil {
			return fmt.Errorf("show config: %w", err)
		}
	}

	if err := tw.Flush(); err != nil {
		return fmt.Errorf("show config: %w", err)
	}

	return nil
}

func format(v any) string {
	switch x := v.(type) {
	case string:
		return strconv.Quote(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case time.Duration:
		return x.String()
	default:
		return fmt.Sprint(x)
	}
}
