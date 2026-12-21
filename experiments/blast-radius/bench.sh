#!/usr/bin/env bash
# Wider blast-radius test (issue #1). Builds one binary per tool, then:
#   1. parses every file of each repository with each runtime;
#   2. runs the diff test with each tool;
#   3. runs the oracles (go/types, TypeScript, jedi) on the small and medium repositories;
#   4. writes the log to results/run.log and its Markdown summary to results/summary.md.
# Usage: ./bench.sh   (BENCH = directory of the clones, default ~/projects/nyw-bench;
#                     PY = Python with jedi, default .venv/bin/python made by fetch.sh)
set -euo pipefail
cd "$(dirname "$0")"

BENCH=${BENCH:-$HOME/projects/nyw-bench}
COMMITS=${COMMITS:-20}
PY=${PY:-.venv/bin/python}
# git grep hits depend only on repository, commit and name: computed once,
# shared by all tools. Delete the directory to start afresh.
GREP_CACHE=${GREP_CACHE:-cache/grep}
RUNTIMES=(gotreesitter bonsai gositter)
SUBSET="grammar_subset grammar_subset_go grammar_subset_python grammar_subset_typescript grammar_subset_javascript grammar_subset_java grammar_subset_rust"

# repository:language:oracle (go, ts, py or -)
REPOS=(
	gin:go:go caddy:go:go terraform:go:-
	requests:python:py scikit-learn:python:py django:python:py
	darkreader:typescript:ts vue:typescript:ts material-ui:typescript:-
	axios:javascript:ts babel:javascript:-
	gson:java:- lucene:java:-
	bat:rust:- tokio:rust:- ruff:rust:-
)

mkdir -p bin results
S=results/run.log
: > $S

echo "# $(date -u +%Y-%m-%dT%H:%M:%SZ), $(go version)" >> $S
build() { # name, tags
	CGO_ENABLED=0 go build -trimpath -tags "$2" -o "bin/br-$1" .
	echo "binary br-$1: $(stat -c %s "bin/br-$1") bytes" >> $S
}
build grep ""
build gotreesitter "tool_gotreesitter gotreesitter_no_copyleft $SUBSET"
build bonsai tool_bonsai
build gositter tool_gositter
go build -o bin/oracle-go ./oracle-go

for entry in "${REPOS[@]}"; do
	IFS=: read -r repo lang oracle <<< "$entry"
	r=$BENCH/$repo
	echo "repo $repo ($lang): $(git -C "$r" rev-parse --short HEAD)" >> $S
	for rt in "${RUNTIMES[@]}"; do
		"bin/br-$rt" -mode parse -tool "$rt" -repo "$r" -lang "$lang" > "results/$repo-parse-$rt.jsonl" 2>> $S
	done
	for tool in grep "${RUNTIMES[@]}"; do
		"bin/br-$tool" -mode diff -tool "$tool" -repo "$r" -lang "$lang" -commits "$COMMITS" -grep-cache "$GREP_CACHE" > "results/$repo-$tool.jsonl" 2>> $S
	done
	# The oracle reads the symbols found by gositter, the chosen runtime.
	in=results/$repo-gositter.jsonl out=results/$repo-oracle.jsonl
	case $oracle in
	go) bin/oracle-go -repo "$r" < "$in" > "$out" || echo "oracle failed: $repo" >> $S ;;
	ts) node oracle-ts/oracle.js "$r" < "$in" > "$out" || echo "oracle failed: $repo" >> $S ;;
	py) "$PY" -I oracle-py/oracle.py "$r" < "$in" > "$out" || echo "oracle failed: $repo" >> $S ;;
	esac
done

python3 -I compare.py results >> $S
python3 -I summarize.py $S > results/summary.md
# Align the tables like the rest of the repository (make lint checks it).
if command -v dprint > /dev/null; then dprint fmt results/summary.md; fi
cat results/summary.md
