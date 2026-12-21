// Gives the exact references of the changed symbols found by blast-radius,
// with the TypeScript language service (findReferences). Reads the JSON lines
// of a "diff" run on stdin, writes one JSON line per symbol.
// Usage: node oracle.js <repo> < diff.jsonl
"use strict";
const ts = require("typescript");
const fs = require("fs");
const os = require("os");
const path = require("path");
const { execFileSync } = require("child_process");
const readline = require("readline");

const repo = process.argv[2];
const exts = [".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs"];

function listFiles(dir) {
  const out = [];
  const walk = (d) => {
    for (const e of fs.readdirSync(d, { withFileTypes: true })) {
      if (e.name === "node_modules" || e.name === ".git") continue;
      const p = path.join(d, e.name);
      if (e.isDirectory()) walk(p);
      else if (exts.some((x) => e.name.endsWith(x))) out.push(p);
    }
  };
  walk(dir);
  return out;
}

function compilerOptions(dir) {
  let options = {};
  const cfg = path.join(dir, "tsconfig.json");
  if (fs.existsSync(cfg)) {
    const read = ts.readConfigFile(cfg, ts.sys.readFile);
    if (!read.error) options = ts.parseJsonConfigFileContent(read.config, ts.sys, dir).options;
  }
  return { ...options, allowJs: true, noEmit: true, skipLibCheck: true };
}

function oracle(commit, symbols) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "oracle-ts-"));
  try {
    execFileSync("sh", ["-c", 'git -C "$1" archive "$2" | tar -x -C "$3"', "sh", repo, commit, dir]);
    const files = listFiles(dir);
    const options = compilerOptions(dir);
    const host = {
      getScriptFileNames: () => files,
      getScriptVersion: () => "1",
      getScriptSnapshot: (f) => (fs.existsSync(f) ? ts.ScriptSnapshot.fromString(fs.readFileSync(f, "utf8")) : undefined),
      getCurrentDirectory: () => dir,
      getCompilationSettings: () => options,
      getDefaultLibFileName: (o) => ts.getDefaultLibFilePath(o),
      fileExists: ts.sys.fileExists,
      readFile: ts.sys.readFile,
      readDirectory: ts.sys.readDirectory,
      directoryExists: ts.sys.directoryExists,
      getDirectories: ts.sys.getDirectories,
    };
    const ls = ts.createLanguageService(host, ts.createDocumentRegistry());
    const rel = (f) => path.relative(dir, f).split(path.sep).join("/");
    const results = [];
    for (const s of symbols) {
      const r = { commit, name: s.name, path: s.path, start: s.start, found: false, refs: [], load_errors: 0 };
      const file = path.join(dir, s.path);
      const text = fs.existsSync(file) ? fs.readFileSync(file, "utf8") : "";
      const lines = text.split("\n");
      const re = new RegExp(`(?<![\\w$])${s.name.replace(/[$]/g, "\\$")}(?![\\w$])`);
      let pos = -1;
      let offset = lines.slice(0, s.start - 1).reduce((n, l) => n + l.length + 1, 0);
      for (let i = s.start - 1; i < Math.min(s.end, lines.length); i++) {
        const m = re.exec(lines[i]);
        if (m) {
          pos = offset + m.index;
          break;
        }
        offset += lines[i].length + 1;
      }
      if (pos >= 0) {
        let refs;
        try {
          refs = ls.findReferences(file, pos);
        } catch (e) {
          r.load_errors = 1;
        }
        if (refs) {
          r.found = true;
          const seen = new Set();
          for (const group of refs) {
            for (const ref of group.references) {
              if (ref.fileName.includes("node_modules")) continue;
              const sf = ls.getProgram().getSourceFile(ref.fileName);
              const line = sf.getLineAndCharacterOfPosition(ref.textSpan.start).line + 1;
              const p = rel(ref.fileName);
              const k = p + ":" + line;
              if (seen.has(k) || (p === s.path && line >= s.start && line <= s.end)) continue;
              seen.add(k);
              r.refs.push({ path: p, line });
            }
          }
        }
      }
      results.push(r);
    }
    return results;
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

(async () => {
  for await (const line of readline.createInterface({ input: process.stdin, crlfDelay: Infinity })) {
    if (!line.trim()) continue;
    const c = JSON.parse(line);
    if (!c.symbols || c.symbols.length === 0) continue;
    for (const r of oracle(c.commit, c.symbols)) process.stdout.write(JSON.stringify(r) + "\n");
  }
})();
