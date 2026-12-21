"""Compares the usages kept by each tool with the oracle references.

Usage: python3 -I compare.py results/   (reads <repo>-<tool>.jsonl and <repo>-oracle.jsonl)

A kept hit is right when the oracle has a reference on the same file and line.
Only symbols that the oracle found are scored; a tool's symbols are matched
to them by commit, name and file. "Recall" counts the symbols the tool found;
"Recall, all" also counts as missed every reference of an oracle symbol that
the tool did not find at all. Oracles start from the symbols of one parser,
so this compares tools with each other, not with the true set of changed
symbols.

Also prints the effect of skipping symbols with many hits, and the noisiest
symbols, for the chosen runtime.
"""

import json
import pathlib
import sys

TOOLS = ["grep", "gotreesitter", "bonsai", "gositter"]


def load(path):
    with open(path, encoding="utf-8") as f:
        return [json.loads(line) for line in f if line.strip()]


CAPS = [None, 500, 200, 100]  # hits per symbol above which a symbol is skipped
CHOSEN = "gositter"


def table(head, rows):
    print("| " + " | ".join(head) + " |")
    print("|" + "---|" * len(head))
    for r in rows:
        print("| " + " | ".join(str(c) for c in r) + " |")
    print()


def main(results):
    rows = []
    pooled = []  # (kept, refs) per symbol of the chosen tool, for the cap and noise tables
    noise = []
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
            matched = set()
            for c in load(diff_file):
                for s in c["symbols"] or []:
                    key = (c["commit"], s["name"], s["path"])
                    refs = truth.get(key)
                    if refs is None or key in matched:
                        continue
                    matched.add(key)
                    symbols += 1
                    kept = {(h["path"], h["line"]) for h in s.get("kept") or []}
                    tp += len(kept & refs)
                    fp += len(kept - refs)
                    fn += len(refs - kept)
                    if tool == CHOSEN:
                        pooled.append((kept, refs))
                        noise.append((len(kept - refs), len(kept & refs), repo, s["name"], s["kind"], s["path"]))
            unseen = sum(len(refs) for key, refs in truth.items() if key not in matched)
            n_unseen = sum(1 for key in truth if key not in matched)
            precision = tp / (tp + fp) if tp + fp else float("nan")
            recall = tp / (tp + fn) if tp + fn else float("nan")
            recall_all = tp / (tp + fn + unseen) if tp + fn + unseen else float("nan")
            rows.append((repo, tool, symbols, n_unseen, tp, fp, fn, unseen,
                         f"{precision:.2f}", f"{recall:.2f}", f"{recall_all:.2f}"))

    print("## Quality against the oracles")
    print()
    table(["Repository", "Tool", "Symbols", "Symbols missed", "Right", "Extra", "Missed",
           "Refs of missed symbols", "Precision", "Recall", "Recall, all"], rows)

    print(f"## Skipping symbols with many hits ({CHOSEN}, repositories with an oracle pooled)")
    print()
    cap_rows = []
    for cap in CAPS:
        tp = fp = fn = skipped = 0
        for kept, refs in pooled:
            if cap is not None and len(kept) > cap:
                kept = set()
                skipped += 1
            tp += len(kept & refs)
            fp += len(kept - refs)
            fn += len(refs - kept)
        cap_rows.append(("no limit" if cap is None else cap, skipped, tp + fp,
                         f"{tp / (tp + fp):.2f}" if tp + fp else "nan", f"{tp / (tp + fn):.2f}" if tp + fn else "nan"))
    table(["Hits per symbol, at most", "Symbols skipped", "Kept hits", "Precision", "Recall"], cap_rows)
    total_fp = sum(n[0] for n in noise)
    top = sorted(noise, reverse=True)[:12]
    print(f"## Noisiest symbols ({CHOSEN})")
    print()
    print(f"- {total_fp:,} extra hits in all; these {len(top)} symbols hold {sum(n[0] for n in top):,}.")
    print()
    table(["Repository", "Symbol", "Kind", "File", "Extra", "Right"],
          [(r, f"`{n}`", k, f"`{p}`", e, t) for e, t, r, n, k, p in top])


if __name__ == "__main__":
    main(pathlib.Path(sys.argv[1] if len(sys.argv) > 1 else "results"))
