#!/usr/bin/env bash
# Prepares the blast-radius test (issue #1): clones the test repositories and
# downloads dependencies. Needs network. Safe to run again: existing clones
# are only updated.
# Usage: ./fetch.sh   (BENCH = directory of the clones, default ~/projects/nyw-bench)
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd)
BENCH=${BENCH:-$HOME/projects/nyw-bench}
mkdir -p "$BENCH"
cd "$BENCH"

repos=(
	gin-gonic/gin caddyserver/caddy hashicorp/terraform
	psf/requests scikit-learn/scikit-learn django/django
	vuejs/core darkreader/darkreader mui/material-ui
	axios/axios babel/babel
	google/gson apache/lucene
	sharkdp/bat tokio-rs/tokio astral-sh/ruff
)

# 1. Full clones (the sandbox cannot fetch missing objects later).
for r in "${repos[@]}"; do
	d=${r#*/}
	[ "$d" = core ] && d=vue
	if [ -d "$d/.git" ]; then
		git -C "$d" fetch --quiet origin
	else
		echo "cloning $r"
		git clone --quiet "https://github.com/$r.git" "$d"
	fi
done

# 2. Module dependencies of the Go repositories, for the go/types oracle.
for d in gin caddy terraform; do
	(cd "$d" && go mod download)
done

# 3. Go modules of the test (versions pinned in go.mod).
(cd "$HERE" && go mod download)

# 4. TypeScript 5 for the TypeScript oracle (version pinned in package.json).
(cd "$HERE/oracle-ts" && npm ci)

# 5. jedi for the Python oracle (version pinned in requirements.txt).
(cd "$HERE" && { [ -d .venv ] || python3 -m venv .venv; } && .venv/bin/pip install -q -r oracle-py/requirements.txt)

du -sh -- */ | sort -h
echo "done"
