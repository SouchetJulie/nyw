"""Compares the usages kept by each tool with the oracle references.

Usage: python3 -I compare.py results/   (reads <repo>-<tool>.jsonl and <repo>-oracle.jsonl)

A kept hit is right when the oracle has a reference on the same file and line.
Only symbols that the oracle found are scored; grep symbols are matched to
them by commit, name and file.
"""

import collections
import json
import pathlib
import sys

TOOLS = ["grep", "gotreesitter", "bonsai", "gositter"]


def load(path):
    with open(path, encoding="utf-8") as f:
        return [json.loads(line) for line in f if line.strip()]


def main(results):
    rows = []
    for oracle_file in sorted(results.glob("*-oracle.jsonl")):
        repo = oracle_file.name.removesuffix("-oracle.jsonl")
        truth = {}
        for r in load(oracle_file):
            if r["found"]:
                truth[(r["commit"], r["name"], r["path"])] = {(x["path"], x["line"]) for x in r["refs"]}
        for tool in TOOLS:
            diff_file = results / f"{repo}-{tool}.jsonl"
            if not diff_file.exists():
                continue
            tp = fp = fn = symbols = 0
            for c in load(diff_file):
                for s in c["symbols"] or []:
                    refs = truth.get((c["commit"], s["name"], s["path"]))
                    if refs is None:
                        continue
                    symbols += 1
                    kept = {(h["path"], h["line"]) for h in s.get("kept") or []}
                    tp += len(kept & refs)
                    fp += len(kept - refs)
                    fn += len(refs - kept)
            precision = tp / (tp + fp) if tp + fp else float("nan")
            recall = tp / (tp + fn) if tp + fn else float("nan")
            rows.append((repo, tool, symbols, tp, fp, fn, precision, recall))
    print("| Repository | Tool | Symbols | Right | Extra | Missed | Precision | Recall |")
    print("|---|---|---|---|---|---|---|---|")
    for repo, tool, n, tp, fp, fn, p, r in rows:
        print(f"| {repo} | {tool} | {n} | {tp} | {fp} | {fn} | {p:.2f} | {r:.2f} |")


if __name__ == "__main__":
    main(pathlib.Path(sys.argv[1] if len(sys.argv) > 1 else "results"))
