"""Gives the references of the changed Python symbols found by blast-radius,
with jedi (static inference, no code is run). Reads the JSON lines of a "diff"
run on stdin, writes one JSON line per symbol, like the Go and TypeScript
oracles.

Usage: python -I oracle-py/oracle.py <repo> < diff.jsonl

Python is dynamic: references made through getattr, strings or untyped
values are out of reach, so recall measured against jedi is an upper bound
of the real recall.
"""

import json
import pathlib
import re
import subprocess
import sys
import tempfile

import jedi


def export(repo, commit, dest):
    archive = subprocess.run(["git", "-C", repo, "archive", commit], check=True, capture_output=True)
    subprocess.run(["tar", "-x", "-C", dest], input=archive.stdout, check=True)


def oracle(repo, commit, symbols):
    with tempfile.TemporaryDirectory(prefix="oracle-py-") as tmp:
        root = pathlib.Path(tmp)
        export(repo, commit, tmp)
        # src layout: the package is imported from src/, not from the root.
        extra = [str(root / "src")] if (root / "src").is_dir() else []
        project = jedi.Project(root, added_sys_path=extra, smart_sys_path=True)
        for s in symbols:
            r = {"commit": commit, "name": s["name"], "path": s["path"], "start": s["start"],
                 "found": False, "refs": [], "load_errors": 0}
            file = root / s["path"]
            try:
                lines = file.read_text(encoding="utf-8").split("\n")
            except (OSError, UnicodeDecodeError):
                lines = []
            word = re.compile(r"(?<![\w])" + re.escape(s["name"]) + r"(?![\w])")
            pos = None
            for i in range(s["start"] - 1, min(s["end"], len(lines))):
                m = word.search(lines[i])
                if m:
                    pos = (i + 1, m.start())
                    break
            if pos:
                try:
                    script = jedi.Script(path=str(file), project=project)
                    refs = script.get_references(*pos, scope="project")
                except Exception:  # noqa: BLE001 - jedi fails on some constructs; count it
                    r["load_errors"] = 1
                    refs = None
                if refs is not None:
                    r["found"] = True
                    seen = set()
                    for ref in refs:
                        if ref.module_path is None:
                            continue
                        try:
                            p = pathlib.Path(ref.module_path).relative_to(root).as_posix()
                        except ValueError:
                            continue  # outside the repository: standard library, site-packages
                        key = (p, ref.line)
                        if key in seen or (p == s["path"] and s["start"] <= ref.line <= s["end"]):
                            continue
                        seen.add(key)
                        r["refs"].append({"path": p, "line": ref.line})
            yield r


def main():
    repo = sys.argv[1]
    for line in sys.stdin:
        if not line.strip():
            continue
        c = json.loads(line)
        if not c.get("symbols"):
            continue
        for r in oracle(repo, c["commit"], c["symbols"]):
            print(json.dumps(r), flush=True)


if __name__ == "__main__":
    main()
