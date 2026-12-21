# Results: blast-radius parsers (issue #1)

**Decision: `gositter`, behind an internal tree interface.** Decided on 2026-12-21; see [DECISIONS.md](../../DECISIONS.md) and [ADR 14](../../docs/adr/0014-deterministic-blast-radius.md).

This document reports two runs. The second one, on 16 repositories and 6 languages, is the basis of the decision. The first one, on 3 repositories, is summarized at the end because it shaped the method of the second.

## Summary

- **Recall is what matters, and a parser gets it for the symbols it finds.** With usages found by `git grep -w` and only the hits inside comments or strings dropped, `gositter` finds 0.99–1.00 of the references given by the oracles: `go/types` for Go, the TypeScript compiler for TypeScript and JavaScript, jedi for Python. Plain `git grep` with regex definitions misses changed symbols, and with them up to 71 % of the references (django).
- **Main bias: whether `gositter` finds all the changed symbols is not measured.** The oracles start from the symbols that `gositter` found, so it misses none by construction, and a changed symbol it does not see is invisible to the test. Measuring it would need an oracle that finds the changed symbols of a diff on its own (`go/ast` for Go, the TypeScript compiler, jedi).
- **Precision is low (0.04–0.39 for `gositter`) and the noise is predictable.** Two thirds of the wrong hits come from symbols with more than 500 hits, mostly methods with very common names (`value`, `render`, `setup`, `fit`, `__init__`). Skipping those symbols raises pooled precision from 0.11 to 0.27 and cuts the volume by 2.5, for a recall of 0.98. Ranking under the token cap must handle this.
- **`bonsai` and `gositter` return exactly the same results**, line for line, on all 16 repositories. `gotreesitter` matches them except on Python, where its tree departs from upstream tree-sitter: it misses module and class variables, and up to 21 % of the references (scikit-learn).
- **`gositter` is the fastest (20 s for 37,475 files, against 34 s and 38 s) and the smallest (10.0 MB for 6 languages, against 15.7 MB and 16.7 MB).**
- **All upstream grammars lag behind recent syntax.** Errors stay local to the statement, and the rest of the file is analysed normally.

## Method

### Repositories

Chosen from the repositories of [SWE-bench Multilingual](https://swebench.com/multilingual) and [Multi-SWE-bench](https://huggingface.co/datasets/ByteDance-Seed/Multi-SWE-bench) where possible, with a small, a medium and a large one per language when available. Full clones, at the head of the default branch on 2026-12-21; `fetch.sh` checks out these commits.

| Language   | Repository                | Commit        | Files  | MB   |
| ---------- | ------------------------- | ------------- | ------ | ---- |
| Go         | gin-gonic/gin             | `fb80bbd`     | 99     | 0.7  |
| Go         | caddyserver/caddy         | `5e8b49ad`    | 429    | 4.3  |
| Go         | hashicorp/terraform       | `ff79b3b490`  | 2,095  | 22.2 |
| Python     | psf/requests              | `76dfda3d`    | 37     | 0.4  |
| Python     | scikit-learn/scikit-learn | `3426b1c6a9`  | 1,045  | 16.3 |
| Python     | django/django             | `75c356457b`  | 2,943  | 19.7 |
| TypeScript | darkreader/darkreader     | `e08b147b`    | 158    | 1.0  |
| TypeScript | vuejs/core                | `f6d7e14af`   | 488    | 4.8  |
| TypeScript | mui/material-ui           | `23c3ded7d0`  | 2,814  | 3.6  |
| JavaScript | axios/axios               | `ff6f6289`    | 259    | 1.6  |
| JavaScript | babel/babel               | `3b0ad9e9b7`  | 17,746 | 16.7 |
| Java       | google/gson               | `e44a74aa`    | 271    | 2.1  |
| Java       | apache/lucene             | `fdb37c301a6` | 6,134  | 52.9 |
| Rust       | sharkdp/bat               | `486090bd`    | 68     | 0.8  |
| Rust       | tokio-rs/tokio            | `5fb19a83`    | 824    | 6.3  |
| Rust       | astral-sh/ruff            | `13beffa1b0`  | 2,065  | 31.1 |

Files are those of the language at the commit: `.go`, `.py`, `.ts`/`.mts`/`.cts`, `.js`/`.mjs`/`.cjs`, `.java`, `.rs`. `.tsx` and `.jsx` are not covered.

### Tools

| Tool                                                                   | Version | What it is                                                                                                   |
| ---------------------------------------------------------------------- | ------- | ------------------------------------------------------------------------------------------------------------ |
| `git grep`                                                             | —       | Baseline: definitions by regular expressions, each running to the next one; no filtering of usages           |
| [`gotreesitter`](https://pkg.go.dev/github.com/odvcencio/gotreesitter) | v0.59.0 | tree-sitter runtime rewritten in pure Go; 206 grammars in one module                                         |
| [`bonsai`](https://pkg.go.dev/github.com/msuozzo/bonsai)               | v0.5.0  | tree-sitter compiled to WebAssembly, then translated to Go by wasm2go; one module per grammar                |
| [`gositter`](https://pkg.go.dev/github.com/dobbo-ca/gositter)          | v0.2.0  | Port of the tree-sitter 0.25.0 runtime to pure Go; 21 grammars; its author compares trees with the C runtime |

All are MIT, without cgo. Each parser runtime is converted to one common tree (`tree.go`), so the rules below are the same for all three and only the runtime changes. `transit` was dropped after the first run.

### Steps of the `diff` test

1. **Commits**: the latest 20 non-merge commits that change files of the language, skipping commits that change more than 50 such files and commits that change exactly the same files as one already kept.
2. **Changed symbols**: for each changed line (new side of the diff; a pure deletion counts as the line where it happened), the innermost definition that contains it. A change in a method names the method, not its class. Definitions come from our own rules by node kind (`defs.go`), not from the tags queries shipped with the libraries, which missed Go `const`/`var` and TypeScript arrow functions in the first run. A commit keeps one symbol per name and file: a name changed in two files makes two symbols, each with its own oracle references. Their `git grep` hits are the same, so they count once per symbol in the totals: 6,887 of the 59,794 hits kept by `gositter` on the eight repositories with an oracle (12 %). nyw should show them once.
3. **Usages by name, one hop**: `git grep -w` on the files of the language at that commit, for names of 3 characters or more, excluding the definition itself.
4. **Filter**: a hit is dropped only if every occurrence of the name on that line lies in a comment or a string (template and f-string interpolations count as code). A file for which the runtime returns no tree keeps all its hits; this never happened in the test. A file whose tree has `ERROR` nodes is filtered like the others, on the comments and strings the parser recognised.

The `parse` test parses every file of the language at the head commit and counts files whose tree has an `ERROR` or `MISSING` node.

### Oracles, precision and recall

The oracles give the references of each changed symbol found by `gositter`, in all four languages; each tool's symbols are matched to them by commit, name and file. So `gositter`, and `bonsai` which finds the same symbols, miss no symbol by construction, and a changed symbol that `gositter` misses is not counted against any tool. Every oracle works on the commit exported with `git archive`, offline.

- **Go** (`oracle-go/`): `go/packages` and `go/types`, tests included. References are the `types.Info.Uses` whose object has the same declaration position.
- **TypeScript and JavaScript** (`oracle-ts/oracle.js`): the TypeScript 5.9.3 language service, `findReferences` on the name of the definition, with the repository's `tsconfig.json` and `allowJs`.
- **Python** (`oracle-py/oracle.py`): jedi 0.20.2, `get_references` over the project, with `src/` added to the import path when the repository has one. jedi infers types statically and runs no code. It is weaker than a type checker: it does not follow untyped values (`s.get(url)` when it cannot infer `s`) nor attributes declared by annotation at class level (`headers: CaseInsensitiveDict`, then `self.headers`). Against jedi, precision is therefore underestimated: a real usage jedi does not see counts as extra. Recall is measured only on the references jedi can see, so it may be overestimated: a usage that both jedi and the tool miss counts nowhere.

A kept hit is **right** if the oracle has a reference on the same file and line.

- **Precision** = right / kept: when the tool says "usage here", how often it is one.
- **Recall** = right / references: how many of the real usages the tool found, for the symbols the tool found. A symbol the oracle cannot locate in the commit is left out.
- **Recall, all symbols**: the same, counting as missed every reference of a changed symbol that the tool did not find at all.

For nyw, recall matters most: a missed usage can hide a bug outside the diff, and no later step will find it. Low precision costs tokens, which ranking can limit.

## Results

All the measures, per repository and tool: [results/summary.md](results/summary.md).

### Quality against the oracles

| Repository   | Tool                 | Symbols | Symbols missed | Right | Extra  | Missed | Precision | Recall | Recall, all symbols |
| ------------ | -------------------- | ------- | -------------- | ----- | ------ | ------ | --------- | ------ | ------------------- |
| gin          | `git grep`           | 282     | 7              | 1,317 | 2,660  | 2      | 0.33      | 1.00   | 1.00                |
| gin          | parsers              | 289     | 0              | 1,322 | 2,078  | 0      | 0.39      | 1.00   | 1.00                |
| caddy        | `git grep`           | 116     | 1              | 889   | 4,587  | 1      | 0.16      | 1.00   | 1.00                |
| caddy        | parsers              | 117     | 0              | 889   | 3,735  | 1      | 0.19      | 1.00   | 1.00                |
| darkreader   | `git grep`           | 49      | 11             | 168   | 790    | 4      | 0.18      | 0.98   | 0.86                |
| darkreader   | parsers              | 60      | 0              | 195   | 767    | 0      | 0.20      | 1.00   | 1.00                |
| vue          | `git grep`           | 26      | 21             | 669   | 267    | 1      | 0.71      | 1.00   | 0.93                |
| vue          | parsers              | 47      | 0              | 720   | 18,562 | 0      | 0.04      | 1.00   | 1.00                |
| axios        | `git grep`           | 103     | 52             | 626   | 2,598  | 54     | 0.19      | 0.92   | 0.55                |
| axios        | parsers              | 155     | 0              | 1,127 | 9,853  | 8      | 0.10      | 0.99   | 0.99                |
| requests     | `git grep`           | 289     | 112            | 1,339 | 4,099  | 13     | 0.25      | 0.99   | 0.90                |
| requests     | `gotreesitter`       | 295     | 106            | 1,372 | 2,515  | 4      | 0.35      | 1.00   | 0.92                |
| requests     | `bonsai`, `gositter` | 401     | 0              | 1,478 | 7,140  | 6      | 0.17      | 1.00   | 1.00                |
| scikit-learn | `git grep`           | 75      | 14             | 226   | 10,866 | 10     | 0.02      | 0.96   | 0.76                |
| scikit-learn | `gotreesitter`       | 76      | 13             | 236   | 7,331  | 0      | 0.03      | 1.00   | 0.79                |
| scikit-learn | `bonsai`, `gositter` | 89      | 0              | 297   | 7,355  | 0      | 0.04      | 1.00   | 1.00                |
| django       | `git grep`           | 58      | 24             | 150   | 4,805  | 4      | 0.03      | 0.97   | 0.28                |
| django       | `gotreesitter`       | 74      | 8              | 523   | 3,534  | 0      | 0.13      | 1.00   | 0.99                |
| django       | `bonsai`, `gositter` | 82      | 0              | 527   | 3,749  | 0      | 0.12      | 1.00   | 1.00                |

"Parsers" stands for `gotreesitter`, `bonsai` and `gositter`, whose results are identical on the Go, TypeScript and JavaScript repositories. The zeros in "Symbols missed" for `bonsai` and `gositter` come from the method (see the oracles), not from a measure.

- The parsers find more changed symbols than the regexes (47 against 26 on vue), and so more right usages. On django, the symbols that `git grep` misses hold 71 % of the references (373 of 527).
- The high precision of `git grep` on vue is not a better result: it misses the methods whose names cause the noise.
- The few references missed by `gositter` on requests are those of names shorter than 3 characters (`KD`, `ok`, `_D`), which the test does not search on purpose.
- Depending on the repository, the filter drops 3–32 % of the raw hits of the parsers ([diff test](results/summary.md#diff-test)).

### Where the noise comes from

The noisiest name of each repository with an oracle (`gositter`):

| Repository   | Symbol     | Kind                                    | Extra | Right |
| ------------ | ---------- | --------------------------------------- | ----- | ----- |
| scikit-learn | `fit`      | method, `cluster/_hdbscan/hdbscan.py`   | 6,183 | 1     |
| vue          | `value`    | method, `reactivity/src/ref.ts`         | 4,590 | 1     |
| django       | `__init__` | method, `conf/__init__.py`              | 1,536 | 0     |
| axios        | `axios`    | variable, in a test                     | 1,071 | 5     |
| caddy        | `Close`    | method, in a test                       | 573   | 0     |
| requests     | `url`      | variable, `_types.py`                   | 357   | 0     |
| gin          | `Header`   | method, in a test                       | 325   | 0     |
| darkreader   | `get`      | function, `background/utils/network.ts` | 152   | 1     |

On vue, `render` and `setup`, methods of object literals in tests, each changed in several files, come next with about 2,000 and 1,200 extra hits per file. The 12 noisiest symbols hold 25,334 of the 53,239 extra hits ([noisiest symbols](results/summary.md#noisiest-symbols-gositter)), and symbols with more than 500 hits hold 36,034 (68 %).

Effect of skipping every symbol above a number of kept hits (`gositter`, the eight repositories with an oracle pooled):

| Hits per symbol, at most | Symbols skipped | Kept hits | Precision | Recall |
| ------------------------ | --------------- | --------- | --------- | ------ |
| no limit                 | 0               | 59,794    | 0.11      | 1.00   |
| 500                      | 28              | 23,642    | 0.27      | 0.98   |
| 200                      | 46              | 18,720    | 0.31      | 0.87   |
| 100                      | 102             | 10,447    | 0.37      | 0.58   |

This is not the ranking itself, only a sign of what it can gain: a few common names hold most of the noise. The skipping table and the list of the noisiest symbols come from `compare.py`.

### The three runtimes

**Agreement.** On every repository, `bonsai` and `gositter` keep exactly the same hits. `gotreesitter` keeps the same hits on the 13 non-Python repositories. On Python it misses symbols:

| Repository   | Kept by `gotreesitter` | Kept by `bonsai` and `gositter` |
| ------------ | ---------------------- | ------------------------------- |
| requests     | 4,111                  | 8,618                           |
| scikit-learn | 7,567                  | 7,652                           |
| django       | 4,057                  | 4,276                           |

Cause: `gotreesitter` returns `module > assignment` where upstream tree-sitter-python, `bonsai` and `gositter` return `module > expression_statement > assignment`. Our rule for module and class variables follows the upstream shape, so `gotreesitter` misses them (106 symbols in requests, such as `CONTENT_CHUNK_SIZE`). Against jedi, `gotreesitter` loses 8 % of the references on requests, 21 % on scikit-learn and 1 % on django (table above).

**Parse errors and time** (all files, head commit):

| Repository   | Files      | `gotreesitter` errors / ms | `bonsai` errors / ms | `gositter` errors / ms |
| ------------ | ---------- | -------------------------- | -------------------- | ---------------------- |
| gin          | 99         | 1 / 195                    | 1 / 201              | 1 / 111                |
| caddy        | 429        | 0 / 854                    | 0 / 947              | 0 / 554                |
| terraform    | 2,095      | 1 / 4,230                  | 1 / 4,858            | 1 / 2,662              |
| requests     | 37         | 0 / 88                     | 0 / 103              | 0 / 44                 |
| scikit-learn | 1,045      | 0 / 2,504                  | 0 / 2,912            | 0 / 1,455              |
| django       | 2,943      | 0 / 3,399                  | 0 / 4,006            | 0 / 2,053              |
| darkreader   | 158        | 0 / 259                    | 0 / 240              | 0 / 125                |
| vue          | 488        | 0 / 1,050                  | 2 / 1,125            | 2 / 588                |
| material-ui  | 2,814      | 29 / 814                   | 29 / 790             | 29 / 438               |
| axios        | 259        | 0 / 387                    | 0 / 399              | 0 / 201                |
| babel        | 17,746     | 4,349 / 4,677              | 4,358 / 6,324        | 4,358 / 2,666          |
| gson         | 271        | 0 / 368                    | 0 / 411              | 0 / 227                |
| lucene       | 6,134      | 1 / 8,628                  | 1 / 9,197            | 1 / 5,182              |
| bat          | 68         | 2 / 538                    | 2 / 256              | 2 / 216                |
| tokio        | 824        | 0 / 1,453                  | 0 / 1,346            | 0 / 797                |
| ruff         | 2,065      | 3 / 4,652                  | 3 / 4,947            | 3 / 2,632              |
| **Total**    | **37,475** | **4,386 / 34,096**         | **4,397 / 38,062**   | **4,397 / 19,951**     |

Causes of the errors:

- **babel**: 4,353 of the 4,358 files are test fixtures, invalid on purpose or written in syntax proposals. `gotreesitter` reports errors in 9 fewer files; we did not look into why.
- **Recent syntax that upstream grammars do not support yet**, the same for all three runtimes:
  - Go 1.26 `new(expr)` (gin, `binding/binding_test.go`);
  - TypeScript 5.0 `export type * from` (material-ui, 29 `index.ts` files);
  - Java statements before `this(…)` in a constructor (lucene).
- **TypeScript syntax that only `gotreesitter` parses**: on vue, an `import('…')` type in an interface and a property named `in`. Variance annotations (`in T`, `out T`, TypeScript 4.7) are probably in the same case, but this was not observed: `transit` failed on them in the zod files of the first run, and `bonsai` and `gositter` use the same tree-sitter-typescript v0.23.2 as `transit`, but zod was not in the second run.
- **Rust**: test samples of bat and ruff that are not valid Rust on purpose.

An error stays local: tree-sitter recovers, and the definitions and usages of the rest of the file are found. On the commits of the `diff` test, the 12 errors of `bonsai` and `gositter` on vue changed no kept hit.

**Cost.**

|                                                   | `git grep` only | `gotreesitter` | `bonsai`               | `gositter`                                       |
| ------------------------------------------------- | --------------- | -------------- | ---------------------- | ------------------------------------------------ |
| Binary, 6 languages, `CGO_ENABLED=0`, `-trimpath` | 5.1 MB          | 15.7 MB        | 16.7 MB                | 10.0 MB                                          |
| Parse time, all files                             | —               | 34.1 s         | 38.1 s                 | 20.0 s                                           |
| Minimum Go                                        | —               | 1.22           | 1.25                   | 1.25                                             |
| Adding a language                                 | write regexes   | a build tag    | a module and an import | an import (21 grammars in the module)            |
| Maturity                                          | —               | v0.59, active  | v0.5, 4 stars          | v0.2, 1 star                                     |
| Same trees as upstream tree-sitter                | —               | no (Python)    | yes                    | yes, checked by its author against the C runtime |

`gotreesitter` was built with `grammar_subset` tags for the 6 grammars and `gotreesitter_no_copyleft`.

## Alternatives outside tree-sitter

The three runtimes agree because they share the upstream grammars and our rules. Another syntax parser would not change much: recall is already 0.99–1.00 for the symbols found, and the noise comes from searching by name, which no parser fixes. Only name resolution, that is semantic analysis, would raise precision. Not tested here:

| Family                        | Examples                                                                              | Gain                            | Cost for nyw                                                                                         |
| ----------------------------- | ------------------------------------------------------------------------------------- | ------------------------------- | ---------------------------------------------------------------------------------------------------- |
| Parser of the language itself | `go/parser` and `go/types` (pure Go); Python `ast`, TypeScript compiler, `syn` (Rust) | Exact references for Go         | Outside Go, one runtime per language: no more single static binary (decision 8)                      |
| Language servers (LSP)        | gopls, pyright, tsserver, rust-analyzer, jdtls                                        | Exact or inferred references    | One server to install per language, the project's dependencies installed, slow on large repositories |
| SCIP indexes                  | scip-go, scip-python, scip-typescript, scip-java, rust-analyzer                       | References in one common format | Same as language servers, plus an indexing step                                                      |
| Other syntax tools            | universal-ctags, ast-grep, semgrep                                                    | None                            | ctags gives definitions only; ast-grep and semgrep are built on tree-sitter                          |

A possible later extension, to be measured first: an optional precise mode, with `go/types` for Go and an existing language server or SCIP index for the other languages, falling back to search by name.

## Decision

`gositter`, chosen on 2026-12-21:

- it gives upstream trees, so the definition rules are written once against the upstream node types; `gotreesitter` departs from them on Python and loses references there;
- it is the fastest and the smallest;
- its weak points are its youth and a few TypeScript forms that its grammar does not parse (`import('…')` types in interfaces, probably variance annotations).

To limit the risk, nyw reads trees through an internal interface, as this test does: the rules work on a common tree, and changing runtime costs one adapter of about 70 lines (`rt_gositter.go`). `gotreesitter` and `bonsai` stay the known alternatives. The version is pinned and updated on purpose.

Consequences for the implementation:

- Our own definition rules per language, as in `defs.go`; not the shipped tags queries.
- Usages: `git grep -w`, then drop the hits only in comments or strings.
- A file without grammar keeps all its hits, and the report says so.
- Ranking under the token cap must push down names with many hits; the threshold is still to be set.

## Limits

- **The recall of changed symbols is not measured.** The oracles start from the symbols of `gositter`, so its "Symbols missed" is 0 by construction. An oracle that finds the changed symbols of a diff on its own would measure it.
- 20 commits per repository; the oracles cover Go, Python, TypeScript and JavaScript on eight repositories of 37 to 2,943 files, not Java nor Rust.
- The Python oracle (jedi) infers types and misses dynamic references; see the oracles. The references an oracle does not see make precision lower and recall higher than they are.
- The Go oracle loads each commit offline: when a dependency of an old commit is missing from the module cache, some packages fail to type-check (up to 335 errors on caddy), and their references are missing. Precision may be a little underestimated there.
- The TypeScript oracle does not install the repositories' dependencies; references through external packages are not resolved.
- A hit is matched by line: two usages on one line count once.
- `.tsx` and `.jsx` files are not covered.
- Times come from one run on one machine (WSL2), in a sandbox.

## Reproduce

```sh
./fetch.sh   # clones at the commits of the test, and dependencies (Go modules, TypeScript, jedi in .venv); needs network
./bench.sh   # a few hours; git grep hits are cached in cache/grep
```

Raw output (`results/*.jsonl`, 1.7 GB, and the log `results/run.log`) is not committed; its summary [`results/summary.md`](results/summary.md) is.

## First run (3 repositories)

Run earlier the same day on spf13/cobra (Go), pallets/flask (Python) and colinhacks/zod (TypeScript), 10 commits each, with `git grep`, `gotreesitter` and `transit` v0.13.1, using the tags queries shipped with each library. Totals in [`results/run1/summary.md`](results/run1/summary.md).

- `transit` failed on three valid zod files (TypeScript variance annotations) and needs Go ≥ 1.27.1 and one module per grammar: dropped.
- The shipped tags queries missed Go package-level `const`/`var` and TypeScript arrow functions bound to `const`: hence our own rules.
- Filtering usages on `reference.*` tags dropped real usages (Go type references, Python annotations, decorators, function values): hence the comment-and-string filter.
