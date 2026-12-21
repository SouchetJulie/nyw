package config

import (
	"strings"
	"testing"
)

func FuzzDecodeFile(f *testing.F) {
	for _, seed := range []string{
		"max_total_usd: 2.5\nmodels:\n  reviewer:\n    model: claude-x\n",
		"extends:\n  - path: a.yaml\n  - url: https://x.example/a\n    sha256: " + strings.Repeat("ab", 32) + "\n",
		"paths: ['**', '!docs/**']\npricing:\n  m:\n    input: 1_000\n",
		"a: &x [1]\nb: *x\n",
		"---\n---\n",
		"{",
		"max_total_tokens: 0x10\ntimeout: 1h\n",
		"? [a]\n: b\n",
	} {
		f.Add([]byte(seed))
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		file, err := decodeFile(data, "fuzz.yaml", SourceRepo, true)
		if err != nil {
			return
		}

		// What is accepted must be valid and resolvable.
		for _, e := range file.entries {
			if e.set == nil || e.set.check(e.value) != nil {
				t.Fatalf("invalid entry accepted: %+v", e)
			}
		}

		if _, err := resolve(file.entries); err != nil {
			t.Fatalf("accepted entries do not resolve: %v", err)
		}
	})
}
