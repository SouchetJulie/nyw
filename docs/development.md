# Development

> Only the skeleton exists. The rest of this page is the target, set by decision 18; packages are added with the issue that needs them.

## Getting started

Requires Go (version in `go.mod`), a C compiler for the race detector, [golangci-lint](https://golangci-lint.run) and [dprint](https://dprint.dev) for Markdown (versions in `.github/workflows/ci.yml`).

```bash
make check   # lint, tests, static build, known vulnerabilities: same checks as CI
make fmt     # format the code and the Markdown
```

`make vuln` needs network access.

## Repository layout

```
.
├── go.mod
├── Makefile                # same checks locally and in CI
├── cmd/nyw/                # CLI entry point
├── internal/
│   ├── orchestrator/       # loops, stop logic (no LLM)
│   ├── roles/              # reviewer, critic, reflection, fixer
│   ├── protocol/           # JSON schemas: finding, fix_request, fix_report
│   ├── blastradius/        # changed symbols, usages, git co-change, ranking
│   ├── verify/             # fixer verification (scope, tests, waivers, bisect)
│   ├── prompts/            # one file per role, versioned, embedded in the binary
│   ├── tools/              # bounded tools exposed to agents
│   ├── ledger/
│   ├── budget/             # token + USD accounting, estimate
│   ├── pricing/            # PriceSource interface, embedded models.dev snapshot
│   └── providers/          # LLM interface
├── action/                 # GitHub Action (downloads a release)
├── eval/                   # Python harness: datasets, scripts, results
├── docs/                   # this documentation, ADRs in docs/adr/
├── DECISIONS.md
└── EVAL.md
```

Go unit tests sit next to the code they cover (`*_test.go`). `nyw` ships as a single static binary.

The orchestrator is **testable without an LLM**: roles are injected and can be replaced by deterministic fakes, including a fake fixer that returns malformed, out-of-scope or regressing reports to exercise the [verification rules](protocol.md#verification-rules).

## Modularity

- Whatever is expected to change sits behind a small Go interface: LLM provider, role, language parser, context source, price source, output (terminal, JSON, GitHub).
- The orchestrator depends only on these interfaces, never on a concrete provider. A linter enforces it (`depguard`, in `.golangci.yml`).
- No plugins loaded at runtime: they would break the single static binary.

Configuration rules are in [configuration.md](configuration.md#precedence-and-validation).

## Quality

- CI runs `gofmt`, `golangci-lint`, `dprint check` (Markdown), `go test -race` and `govulncheck`.
- The JSON written by models is untrusted input: its parsing is fuzzed.
- Minimum test coverage applies to `orchestrator`, `protocol`, `ledger`, `budget` and `verify` only, where a mistake is costly.
- Few dependencies, each one justified. Dependabot proposes updates every week.
- GitHub Actions are pinned by commit SHA and run with read-only permissions.
