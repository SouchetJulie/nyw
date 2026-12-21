# Results: blast-radius parsers (issue #1)

**Decision: `gositter`, behind an internal tree interface.** Decided on 2026-12-21; see [DECISIONS.md](../../DECISIONS.md) and [ADR 14](../../docs/adr/0014-deterministic-blast-radius.md).

This document reports two runs. The second one, on 16 repositories and 6 languages, is the basis of the decision. The first one, on 3 repositories, is summarized at the end because it shaped the method of the second.

## Summary

- **Recall is what matters, and a parser gets it.** With usages found by `git grep -w` and only the hits inside comments or strings dropped, recall against type-checked references is 0.99–1.00 on Go, TypeScript and JavaScript. Plain `git grep` with regex definitions drops to 0.92 on one repository, because its regexes miss definitions.
- **Precision is low (0.04–0.44) and the noise is predictable.** Almost all wrong hits come from methods with very common names (`value`, `render`, `get`, `Close`). Skipping symbols with more than 500 hits raises pooled precision from 0.11 to 0.33 and cuts the volume by three, for a recall of 0.97. Ranking under the token cap must handle this.
- **`bonsai` and `gositter` return exactly the same results**, line for line, on all 16 repositories. `gotreesitter` matches them except on Python, where its tree departs from upstream tree-sitter and our rules miss module and class variables.
- **`gositter` is the fastest (20 s for 37,475 files, against 34 s and 37 s) and the smallest (9.7 MB for 6 languages, against 15.7 MB and 16.4 MB).**
- **All upstream grammars lag behind recent syntax.** Errors stay local to the statement, and the rest of the file is analysed normally.

## Method

### Repositories

Chosen from the repositories of [SWE-bench Multilingual](https://swebench.com/multilingual) and [Multi-SWE-bench](https://huggingface.co/datasets/ByteDance-Seed/Multi-SWE-bench) where possible, with a small, a medium and a large one per language when available. Full clones, at the head of the default branch on 2026-12-21.

| Language | Repository | Commit | Files | MB |
|---|---|---|---|---|
| Go | gin-gonic/gin | `fb80bbd` | 99 | 0.7 |
| Go | caddyserver/caddy | `5e8b49ad` | 429 | 4.3 |
| Go | hashicorp/terraform | `ff79b3b490` | 2,095 | 22.2 |
| Python | psf/requests | `76dfda3d` | 37 | 0.4 |
| Python | scikit-learn/scikit-learn | `3426b1c6a9` | 1,045 | 16.3 |
| Python | django/django | `75c356457b` | 2,943 | 19.7 |
| TypeScript | darkreader/darkreader | `e08b147b` | 158 | 1.0 |
| TypeScript | vuejs/core | `f6d7e14af` | 488 | 4.8 |
| TypeScript | mui/material-ui | `23c3ded7d0` | 2,814 | 3.6 |
| JavaScript | axios/axios | `ff6f6289` | 259 | 1.6 |
| JavaScript | babel/babel | `3b0ad9e9b7` | 17,746 | 16.7 |
| Java | google/gson | `e44a74aa` | 271 | 2.1 |
| Java | apache/lucene | `fdb37c301a6` | 6,134 | 52.9 |
| Rust | sharkdp/bat | `486090bd` | 68 | 0.8 |
| Rust | tokio-rs/tokio | `5fb19a83` | 824 | 6.3 |
| Rust | astral-sh/ruff | `13beffa1b0` | 2,065 | 31.1 |

Files are those of the language at the commit: `.go`, `.py`, `.ts`/`.mts`/`.cts`, `.js`/`.mjs`/`.cjs`, `.java`, `.rs`. `.tsx` and `.jsx` are not covered.

### Tools

| Tool | Version | What it is |
|---|---|---|
| `git grep` | — | Baseline: definitions by regular expressions, each running to the next one; no filtering of usages |
| [`gotreesitter`](https://pkg.go.dev/github.com/odvcencio/gotreesitter) | v0.59.0 | tree-sitter runtime rewritten in pure Go; 206 grammars in one module |
| [`bonsai`](https://pkg.go.dev/github.com/msuozzo/bonsai) | v0.5.0 | tree-sitter compiled to WebAssembly, then translated to Go by wasm2go; one module per grammar |
| [`gositter`](https://pkg.go.dev/github.com/dobbo-ca/gositter) | v0.2.0 | Port of the tree-sitter 0.25.0 runtime to pure Go; 21 grammars; its author compares trees with the C runtime |

All are MIT, without cgo. Each parser runtime is converted to one common tree (`tree.go`), so the rules below are the same for all three and only the runtime changes. `transit` was dropped after the first run.

### Steps of the `diff` test

1. **Commits**: the latest 20 non-merge commits that change files of the language, skipping commits that change more than 50 such files and commits that change exactly the same files as one already kept.
2. **Changed symbols**: for each changed line (new side of the diff; a pure deletion counts as the line where it happened), the innermost definition that contains it. A change in a method names the method, not its class. Definitions come from our own rules by node kind (`defs.go`), not from the tags queries shipped with the libraries, which missed Go `const`/`var` and TypeScript arrow functions in the first run.
3. **Usages by name, one hop**: `git grep -w` on the files of the language at that commit, for names of 3 characters or more, excluding the definition itself.
4. **Filter**: a hit is dropped only if every occurrence of the name on that line lies in a comment or a string (template and f-string interpolations count as code). A file that fails to parse keeps all its hits.

The `parse` test parses every file of the language at the head commit and counts files whose tree has an `ERROR` or `MISSING` node.

### Oracles, precision and recall

The oracles give the exact references of each changed symbol found by `gotreesitter`; other tools' symbols are matched to them by commit, name and file.

- **Go** (`oracle-go/`): `go/packages` and `go/types`, tests included, on the commit exported with `git archive`, offline. References are the `types.Info.Uses` whose object has the same declaration position.
- **TypeScript and JavaScript** (`oracle-ts/oracle.js`): the TypeScript 5.9.3 language service, `findReferences` on the name of the definition, with the repository's `tsconfig.json` and `allowJs`.

A kept hit is **right** if the oracle has a reference on the same file and line.

- **Precision** = right / kept: when the tool says "usage here", how often it is one.
- **Recall** = right / references: how many of the real usages the tool found.

For nyw, recall matters most: a missed usage can hide a bug outside the diff, and no later step will find it. Low precision costs tokens, which ranking can limit.

## Results

### Quality against the oracles

| Repository | Tool | Symbols | Right | Extra | Missed | Precision | Recall |
|---|---|---|---|---|---|---|---|
| gin | `git grep` | 273 | 1,293 | 2,140 | 2 | 0.38 | 1.00 |
| gin | parsers | 280 | 1,298 | 1,653 | 0 | 0.44 | 1.00 |
| caddy | `git grep` | 114 | 884 | 3,844 | 1 | 0.19 | 1.00 |
| caddy | parsers | 115 | 884 | 3,073 | 1 | 0.22 | 1.00 |
| darkreader | `git grep` | 49 | 168 | 790 | 4 | 0.18 | 0.98 |
| darkreader | parsers | 60 | 195 | 767 | 0 | 0.20 | 1.00 |
| vue | `git grep` | 26 | 669 | 267 | 1 | 0.71 | 1.00 |
| vue | parsers | 45 | 719 | 17,338 | 0 | 0.04 | 1.00 |
| axios | `git grep` | 103 | 626 | 2,598 | 54 | 0.19 | 0.92 |
| axios | parsers | 150 | 1,066 | 9,329 | 6 | 0.10 | 0.99 |

"Parsers" stands for `gotreesitter`, `bonsai` and `gositter`, whose results are identical on these five repositories.

- The parsers find more changed symbols than the regexes (45 against 26 on vue), and so more right usages.
- The high precision of `git grep` on vue is not a better result: it misses the methods whose names cause the noise.
- Depending on the repository, the filter drops 6–32 % of the raw hits of the parsers (`summary.txt`).

### Where the noise comes from

| Repository | Symbol | Kind | Extra | Right |
|---|---|---|---|---|
| vue | `value` | method, `reactivity/src/ref.ts` | 4,590 | 1 |
| vue | `render` | method of an object literal, in a test | 1,987 | 0 |
| vue | `setup` | method of an object literal, in a test | 1,213 | 0 |
| axios | `request` | method, in a test | 999 | 0 |
| axios | `get` | method | 853 | 1 |
| caddy | `Close` | method | 572 | 4 |
| gin | `Header` | method | 325 | 0 |

Effect of skipping every symbol above a number of kept hits (`gositter`, five repositories pooled):

| Hits per symbol, at most | Symbols skipped | Kept hits | Precision | Recall |
|---|---|---|---|---|
| no limit | 0 | 36,322 | 0.11 | 1.00 |
| 500 | 20 | 12,104 | 0.33 | 0.97 |
| 200 | 34 | 8,404 | 0.42 | 0.85 |
| 100 | 63 | 4,447 | 0.42 | 0.45 |

This is not the ranking itself, only a sign of what it can gain: a few common names hold most of the noise.

### The three runtimes

**Agreement.** On every repository, `bonsai` and `gositter` keep exactly the same hits. `gotreesitter` keeps the same hits on the 13 non-Python repositories. On Python it misses symbols:

| Repository | Kept by `gotreesitter` | Kept by `bonsai` and `gositter` |
|---|---|---|
| requests | 2,904 | 5,188 |
| scikit-learn | 7,567 | 7,632 |
| django | 3,457 | 3,676 |

Cause: `gotreesitter` returns `module > assignment` where upstream tree-sitter-python, `bonsai` and `gositter` return `module > expression_statement > assignment`. Our rule for module and class variables follows the upstream shape, so `gotreesitter` misses them (82 symbols in requests, such as `CONTENT_CHUNK_SIZE`). There is no Python oracle, so the loss of recall is not measured.

**Parse errors and time** (all files, head commit):

| Repository | Files | `gotreesitter` errors / ms | `bonsai` errors / ms | `gositter` errors / ms |
|---|---|---|---|---|
| gin | 99 | 1 / 205 | 1 / 211 | 1 / 118 |
| caddy | 429 | 0 / 808 | 0 / 918 | 0 / 505 |
| terraform | 2,095 | 1 / 4,222 | 1 / 4,734 | 1 / 2,761 |
| requests | 37 | 0 / 96 | 0 / 98 | 0 / 44 |
| scikit-learn | 1,045 | 0 / 2,587 | 0 / 2,971 | 0 / 1,521 |
| django | 2,943 | 0 / 3,530 | 0 / 4,044 | 0 / 2,069 |
| darkreader | 158 | 0 / 252 | 0 / 251 | 0 / 125 |
| vue | 488 | 0 / 1,045 | 2 / 1,155 | 2 / 580 |
| material-ui | 2,814 | 29 / 920 | 29 / 837 | 29 / 438 |
| axios | 259 | 0 / 366 | 0 / 400 | 0 / 211 |
| babel | 17,746 | 4,349 / 4,732 | 4,358 / 5,009 | 4,358 / 2,628 |
| gson | 271 | 0 / 358 | 0 / 405 | 0 / 212 |
| lucene | 6,134 | 1 / 8,443 | 1 / 9,114 | 1 / 5,280 |
| bat | 68 | 2 / 532 | 2 / 247 | 2 / 215 |
| tokio | 824 | 0 / 1,372 | 0 / 1,287 | 0 / 726 |
| ruff | 2,065 | 3 / 4,811 | 3 / 5,087 | 3 / 2,683 |
| **Total** | **37,475** | **4,386 / 34,279** | **4,397 / 36,768** | **4,397 / 20,116** |

Causes of the errors:

- **babel**: 4,353 of the 4,358 files are test fixtures, invalid on purpose or written in syntax proposals.
- **Recent syntax that upstream grammars do not support yet**, the same for all three runtimes:
  - Go 1.26 `new(expr)` (gin, `binding/binding_test.go`);
  - TypeScript 5.0 `export type * from` (material-ui, 29 `index.ts` files);
  - Java statements before `this(…)` in a constructor (lucene).
- **TypeScript syntax that only `gotreesitter` parses**: variance annotations (`in T`, `out T`, TypeScript 4.7) in the zod files of the first run, and on vue an `import('…')` type in an interface and a property named `in`. `bonsai` and `gositter` both use tree-sitter-typescript v0.23.2, as did `transit`.
- **Rust**: test samples of bat and ruff that are not valid Rust on purpose.

An error stays local: tree-sitter recovers, and the definitions and usages of the rest of the file are found. On the commits of the `diff` test, the 12 errors of `bonsai` and `gositter` on vue changed no kept hit.

**Cost.**

| | `git grep` only | `gotreesitter` | `bonsai` | `gositter` |
|---|---|---|---|---|
| Binary, 6 languages, `CGO_ENABLED=0`, `-trimpath` | 4.9 MB | 15.7 MB | 16.4 MB | 9.7 MB |
| Parse time, all files | — | 34.3 s | 36.8 s | 20.1 s |
| Minimum Go | — | 1.22 | 1.25 | 1.25 |
| Adding a language | write regexes | a build tag | a module and an import | an import (21 grammars in the module) |
| Maturity | — | v0.59, active | v0.5, 4 stars | v0.2, 1 star |
| Same trees as upstream tree-sitter | — | no (Python) | yes | yes, checked by its author against the C runtime |

`gotreesitter` was built with `grammar_subset` tags for the 6 grammars and `gotreesitter_no_copyleft`.

## Decision

`gositter`, chosen on 2026-12-21:

- it gives upstream trees, so the definition rules are written once against the upstream node types;
- it is the fastest and the smallest;
- its weak points are its youth and a few TypeScript forms that its grammar does not parse (variance annotations, `import('…')` types in interfaces).

To limit the risk, nyw reads trees through an internal interface, as this test does: the rules work on a common tree, and changing runtime costs one adapter of about 70 lines (`rt_gositter.go`). `gotreesitter` and `bonsai` stay the known alternatives. The version is pinned and updated on purpose.

Consequences for the implementation:

- Our own definition rules per language, as in `defs.go`; not the shipped tags queries.
- Usages: `git grep -w`, then drop the hits only in comments or strings.
- A file without grammar keeps all its hits, and the report says so.
- Ranking under the token cap must push down names with many hits; the threshold is still to be set.

## Limits

- 20 commits per repository; the oracles cover Go, TypeScript and JavaScript on five small or medium repositories only.
- The Go oracle loads each commit offline: when a dependency of an old commit is missing from the module cache, some packages fail to type-check (up to 335 errors on caddy), and their references are missing. Precision may be a little underestimated there.
- The TypeScript oracle does not install the repositories' dependencies; references through external packages are not resolved.
- A hit is matched by line: two usages on one line count once.
- `.tsx` and `.jsx` files are not covered.
- Times come from one run on one machine (WSL2), in a sandbox.

## Reproduce

```sh
./fetch.sh   # clones and dependencies, needs network
./bench.sh   # ~1 hour; git grep hits are cached in cache/grep
```

Raw output (`results/*.jsonl`, 1.3 GB) is not committed; `results/summary.txt` is.

## First run (3 repositories)

Run earlier the same day on spf13/cobra (Go), pallets/flask (Python) and colinhacks/zod (TypeScript), 10 commits each, with `git grep`, `gotreesitter` and `transit` v0.13.1, using the tags queries shipped with each library. Totals in `results/run1/summary.txt`.

- `transit` failed on three valid zod files (TypeScript variance annotations) and needs Go ≥ 1.27.1 and one module per grammar: dropped.
- The shipped tags queries missed Go package-level `const`/`var` and TypeScript arrow functions bound to `const`: hence our own rules.
- Filtering usages on `reference.*` tags dropped real usages (Go type references, Python annotations, decorators, function values): hence the comment-and-string filter.
