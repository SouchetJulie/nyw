# Blast-radius parser test (issue #1)

Test to choose the pure-Go parser of the blast radius ([ADR 14](../../docs/adr/0014-deterministic-blast-radius.md)). Results and decision: [RESULTS.md](RESULTS.md).

It is a separate Go module, so its dependencies do not reach `nyw`.

## Files

| File                  | Role                                                                                                              |
| --------------------- | ----------------------------------------------------------------------------------------------------------------- |
| `main.go`             | Modes `parse` (every file at HEAD: errors, time) and `diff` (changed symbols and their usages, on recent commits) |
| `tree.go`             | Common syntax tree, the same for every runtime; comment-and-string filter                                         |
| `defs.go`             | Definition rules by node kind, for Go, Python, TypeScript, JavaScript, Java and Rust                              |
| `grep.go`             | Baseline: definitions by regular expressions                                                                      |
| `rt_*.go`             | One adapter per runtime, compiled in with its build tag: `tool_gotreesitter`, `tool_bonsai`, `tool_gositter`      |
| `git.go`              | Commit sampling, diffs, `git grep` with an on-disk cache                                                          |
| `oracle-go/`          | Exact references with `go/types`                                                                                  |
| `oracle-ts/oracle.js` | Exact references with the TypeScript 5 language service                                                           |
| `oracle-py/oracle.py` | References inferred by jedi, for Python                                                                           |
| `compare.py`          | Precision and recall against the oracles                                                                          |
| `summarize.py`        | Turns the log of `bench.sh` into `results/summary.md`                                                             |
| `bench.sh`            | Builds everything and runs the whole test                                                                         |

## Run

```sh
./fetch.sh   # clones the 16 repositories into ~/projects/nyw-bench and downloads dependencies (network)
./bench.sh   # about one hour; writes results/
```
