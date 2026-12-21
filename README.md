# nyw 

[![CI](https://github.com/SouchetJulie/nyw/actions/workflows/ci.yml/badge.svg)](https://github.com/SouchetJulie/nyw/actions/workflows/ci.yml)

> "No, You're Wrong (and here is why)."
> Pronounced /njuː/, like "new".
>
> Because I got tired of AI assistants telling me "You're so right!"

## What is nyw?

A cost-bounded, adversarial code review loop driven by a deterministic orchestrator.

**Status: early development. Only the skeleton exists: `nyw` cannot review code yet.** See the [roadmap](docs/roadmap.md).

## The idea

Most LLM reviewers do a single pass and raise many false positives. In `nyw`, a reviewer must prove each finding with a concrete failure scenario, and a critic, on a different model by default, tries to refute it. Plain code, not an LLM, decides when to continue, stop or ask a human.

```
diff ─► pre-checks ─► reviewer ⇄ critic ─► ledger ─► reflection ─► report
                          ▲                              │
                          └──── fixer (local only) ◄─────┘
```

- **Bounded cost**: token and dollar limits are checked before each call, whichever models you pick.
- **Beyond the diff**: `nyw` also looks for bugs a change causes in files it does not touch.
- **You stay in charge**: it never pushes or merges. In CI, it only reviews.

## Documentation

| Document                               | Content                                                          |
| -------------------------------------- | ---------------------------------------------------------------- |
| [Architecture](docs/architecture.md)   | Goals, loops, roles, blast radius, security                      |
| [Protocol](docs/protocol.md)           | JSON messages, statuses, verification rules                      |
| [Configuration](docs/configuration.md) | CLI, GitHub Action, models, prices, budgets                      |
| [Evaluation](docs/evaluation.md)       | Datasets, configurations, metrics                                |
| [Development](docs/development.md)     | Repository layout, modularity, quality                           |
| [Roadmap](docs/roadmap.md)             | Milestones and open questions                                    |
| [Decisions](DECISIONS.md)              | Log of every decision, with [ADRs](docs/adr/) for the major ones |

## License

Copyright 2026 [@SouchetJulie](https://github.com/SouchetJulie)

Licensed under the [Apache License 2.0](LICENSE).
