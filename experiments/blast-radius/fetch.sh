#!/usr/bin/env bash
# Prepares the blast-radius test (issue #1): clones the test repositories and
# downloads dependencies. Needs network. Safe to run again: existing clones
# are only updated. Each clone is left at the commit used in RESULTS.md.
# Usage: ./fetch.sh   (BENCH = directory of the clones, default ~/projects/nyw-bench)
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd)
BENCH=${BENCH:-$HOME/projects/nyw-bench}
mkdir -p "$BENCH"
cd "$BENCH"

# repository:commit of the test (RESULTS.md)
repos=(
	gin-gonic/gin:fb80bbdcf8d22f4e2fdc49adaae49ea2b58509f7
	caddyserver/caddy:5e8b49ad6fd12e6509f48b92b66b8c1416917f09
	hashicorp/terraform:ff79b3b490ca06ec4acc0003212f46a0e89c9008
	psf/requests:76dfda3dbbe33933fa68700320ad889a3b97aa6a
	scikit-learn/scikit-learn:3426b1c6a974eff135d8a36291f96203fad0a4db
	django/django:75c356457b9c742933124e6dc2eb7422135c5c30
	vuejs/core:f6d7e14af7f5c581dff512dc510a6b3be4de25fa
	darkreader/darkreader:e08b147ba77b8d3d734b7d6feece876b8db89883
	mui/material-ui:23c3ded7d057b9f561f4901fdd65fd0b1376296b
	axios/axios:ff6f62894640782779f6aeefdc752f02acbed3b4
	babel/babel:3b0ad9e9b72dee3a787a06e994d31f990bdcf8cb
	google/gson:e44a74aa314719656369f5f6773fe0d358f8a8cd
	apache/lucene:fdb37c301a65b01220246d698f31c44f71f298e4
	sharkdp/bat:486090bdb6aa222eef5fe41dc5d7b10315ba0ba2
	tokio-rs/tokio:5fb19a83dcd29e63fbd1c185c3a478607b67bd67
	astral-sh/ruff:13beffa1b01ca94b9a4be791215f68afd47306cb
)

# 1. Full clones (the sandbox cannot fetch missing objects later).
for entry in "${repos[@]}"; do
	r=${entry%%:*} commit=${entry#*:}
	d=${r#*/}
	[ "$d" = core ] && d=vue
	if [ -d "$d/.git" ]; then
		git -C "$d" fetch --quiet origin
	else
		echo "cloning $r"
		git clone --quiet "https://github.com/$r.git" "$d"
	fi
	git -C "$d" switch --quiet --detach "$commit"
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
