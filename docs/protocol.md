# Protocol

Messages exchanged between the orchestrator and the roles, and the rules that apply to them. Roles are named as in [architecture.md](architecture.md#roles): reviewer (R), critic (C), reflection, fixer (F).

## The `finding` schema

R writes as little as possible; the orchestrator fills in everything it can compute (decision 17). This saves tokens and avoids trusting a model on checkable facts.

### Written by the reviewer

```json
{
  "title": "Report shows -1 as a real average",
  "category": "api_contract",
  "severity": "important",
  "scenario": {
    "trigger": "Render() is called with no samples",
    "expected": "\"no data\" is displayed",
    "actual": "\"Average: -1\" is displayed"
  },
  "evidence": [
    { "file": "report.go", "lines": "42-44", "side": "new" },
    { "file": "stats.go", "lines": "11-13", "side": "new" }
  ],
  "duplicate_of": null
}
```

| Key            | Content                                                                                                                     | If invalid                                                              |
| -------------- | --------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------- |
| `title`        | One sentence: the problem, not the solution                                                                                 | Finding dropped                                                         |
| `category`     | `logic`, `boundary`, `arithmetic`, `null`, `concurrency`, `security`, `error_handling`, `resource`, `api_contract`, `other` | Replaced by `other`, which never triggers an automatic merge            |
| `severity`     | `important` (wrong result, crash, vulnerability, data loss) or `minor` (limited effect)                                     | Finding dropped                                                         |
| `scenario`     | `trigger`, `expected`, `actual`, all concrete                                                                               | Finding dropped if any is empty                                         |
| `evidence[]`   | Lines proving the bug; **the first one locates it**. `side: old` cites the version before the change (deleted lines)        | Finding dropped if a citation does not exist, or if none is in the diff |
| `duplicate_of` | Id of a ledger finding, or `null` ([deduplication](#ledger-deduplication))                                                  | Declaration ignored, finding kept                                       |

Code only checks that the scenario is present; C judges its quality. Requiring evidence in the diff also drops real pre-existing bugs: accepted, because `nyw` reviews a change, not the repository. There is no confidence score (it would not be calibrated) and no suggested fix (that is F's job).

Parsing details (`internal/protocol`):

- R's output is a JSON array of findings; anything else fails the whole output. Unknown keys are ignored.
- Each invalid finding is dropped for the first rule it breaks, and counted per reason: `malformed` (not an object), `missing_title`, `invalid_severity`, `incomplete_scenario`, `no_evidence`, `invalid_evidence`, `evidence_not_found`, `no_evidence_in_diff`. Replaced categories and ignored `duplicate_of` are counted too.
- Category, severity and side are trimmed and lowercased. `side` defaults to `new` when missing or blank. `lines` is `"42"`, `"42-44"` or `42`.
- A finding cites at most 10 ranges of at most 50 lines each; beyond that, its evidence is invalid. This keeps a hostile output from copying whole files into the ledger and the next prompts.
- A path must stay inside the repository and out of any `.git` directory: absolute paths, `..`, backslashes and a `.git` segment at any depth (in any case) make the citation invalid. Only files tracked by git are read, without following symbolic links.
- "In the diff" means an added line (`new`) or a deleted line (`old`), not a context line.

### Added by the orchestrator

```json
{
  "id": "F3",
  "round": 1,
  "anchor": { "file": "report.go", "symbol": "Render" },
  "evidence_text": ["…", "…"],
  "evidence_origin": ["call", "diff"],
  "status": "confirmed",
  "flags": [],
  "possibly_related": [],
  "merged": [],
  "fix": null,
  "history": []
}
```

| Key                | Content                                                                                                |
| ------------------ | ------------------------------------------------------------------------------------------------------ |
| `id`               | Unique within the run; links verdicts, commits and report                                              |
| `round`            | Round in which the finding appeared                                                                    |
| `anchor`           | File and enclosing symbol of the first evidence; `symbol` is `null` outside code                       |
| `evidence_text`    | Cited lines, copied when the finding is created: needed for deduplication once lines move              |
| `evidence_origin`  | One value per evidence: `diff`, `call`, `same_class`, `history`, or `explored` (found by R on its own) |
| `status`           | See below                                                                                              |
| `flags`            | `regression`, `unverified_fix`, `out_of_scope`                                                         |
| `possibly_related` | Ids on the same anchor, not merged                                                                     |
| `merged`           | Absorbed findings, with their original text                                                            |
| `fix`              | Last fix attempt ([report](#fix_reportjson-fixer--orchestrator)), or `null`                            |
| `history`          | One entry per change: round, role, old and new status, reason                                          |

### Statuses

| Status           | Meaning                                                   |
| ---------------- | --------------------------------------------------------- |
| `proposed`       | Not judged yet (stays so in M1, which has no critic)      |
| `confirmed`      | Accepted by C, to be fixed                                |
| `rejected`       | Refused, with justification                               |
| `deleted`        | Removed by reflection                                     |
| `escalated`      | Important disagreement, handed to a human                 |
| `disputed`       | Unresolved doubt from C, not escalated: listed, not fixed |
| `fixed`          | Fixed and verified by a test                              |
| `fixed_untested` | Fixed, test waiver accepted                               |

### Other messages

They refer to findings by id:

- C: `finding_id`, `verdict`, `reason`, and `evidence[]` (mandatory for `DISAGREE_EVIDENCE`).
- Reflection: deletions only, with `finding_id` and `reason`.
- Final report: findings, merges, number of findings dropped per reason, `fixed_untested` listed separately with their `alternative_check`, `disputed` findings, cost and stop reason.

## Unresolved disagreements

A `DISAGREE_EVIDENCE` still unresolved after the inner loop makes the finding `rejected`: C brought evidence that R could not answer. It stays listed in the report.

A `DISAGREE_CONCERN` still unresolved after the inner loop is **escalated to a human when its severity is `important`**. Escalation can be turned off (`escalation.enabled: false`). The others (minor severity, or escalation off) become `disputed` (decision 20):

- they are listed in a collapsed "Disputed" section of the report, with the arguments of R and C, `important` ones first;
- they are not sent to F and do not block the loop from stopping;
- in CI, they appear in the summary only, never as inline comments.

A score-based mode is deferred until evaluation data allows calibration.

## Ledger deduplication

The two possible errors do not cost the same: a wrong merge silently hides a real bug, a missed merge costs a few tokens and a visible duplicate. When in doubt, both findings are kept (decision 16).

- **Anchor**: file + enclosing symbol, never a line number. Outside any symbol (e.g. config), the file alone.
- **Declared duplicate**: R sees the ledger and may set `duplicate_of: <id>`. The orchestrator merges only if the id exists, the anchor is the same **and** at least one evidence line is shared.
- **Undeclared duplicate**: same anchor, same category and same evidence lines → merged automatically.
- **Anything else on the same anchor**: both are kept and linked as `possibly_related`.

Evidence lines are compared as normalized text (whitespace ignored), so shifted code still matches. Every merge is logged and listed in the report with the merged finding's original text.

Known limits: two distinct bugs on the same line with the same category are merged (hence the list in the report); a renamed or moved symbol makes its findings reappear once. Text similarity and LLM arbitration are deferred until measurements show a need.

## Fixer protocol

The fixer is the only role that changes code, so its contract with the orchestrator is strict. **F reports; the orchestrator verifies.** Nothing F claims is trusted without an independent check.

### Lifecycle of one outer round

```
Orchestrator                                Fixer F (isolated)
────────────                                ──────────────────
1. create/refresh worktree
   on branch review/<run-id>
2. write fix_request.json  ───────────────►  3. read request
                                             4. per finding:
                                                reproduce → fix → run targeted test
                                                (or file a test_waiver),
                                                or reject with justification
                                             5. commit each fix separately
                                                (message: "fix(<finding-id>): ...")
                                             6. write fix_report.json
7. read + validate report   ◄───────────────
8. verify independently:
   - scope check (touched files)
   - full pre-checks + test suite
   - each claimed commit exists
   - test_waivers: one batched call to C
9. update ledger statuses
10. new diff = base..worktree HEAD
    → next outer round (or stop)
```

F is invoked as **one bounded agent call per outer round** (a headless agent process with a tool allow-list), not a long-lived process. It has no channel to R or C and no memory between rounds beyond what the request contains.

### `fix_request.json` (orchestrator → fixer)

```json
{
  "run_id": "2026-12-18T21-05-abc123",
  "round": 1,
  "worktree": "/abs/path/.worktrees/review-abc123",
  "base_ref": "main",
  "findings": [ { "...": "validated findings, status=confirmed" } ],
  "allowed_paths": ["src/**", "tests/**"],
  "budget": { "max_tool_calls": 30, "max_output_tokens": 8000, "timeout_s": 300 }
}
```

### `fix_report.json` (fixer → orchestrator)

```json
{
  "run_id": "...",
  "round": 1,
  "results": [
    {
      "finding_id": "…",
      "outcome": "fixed | rejected | not_reproduced | skipped_budget",
      "justification": "required unless outcome=fixed",
      "repro_test": "tests/test_stats.py::test_mean_empty",
      "test_waiver": null,
      "commit": "a1b2c3d",
      "files_touched": ["src/stats.py", "tests/test_stats.py"]
    }
  ]
}
```

A failing test is **mandatory** for every fix. When one is impractical (e.g. concurrency), F sets `repro_test` to `null` and files a waiver instead:

```json
"repro_test": null,
"test_waiver": {
  "category": "concurrency",
  "justification": "The race needs a precise interleaving of two goroutines",
  "attempted": "100 parallel runs with -race, no failure observed",
  "alternative_check": "Every access to the map is now under mu"
}
```

- `category`: `concurrency`, `external_dependency`, `environment`, `non_deterministic` or `not_executable`. There is deliberately no `other`: anything else is not eligible for a waiver.
- `attempted`: what F tried, or why nothing could be tried. `alternative_check`: how to verify the fix without a test.
- Exactly one of `repro_test` and `test_waiver` is expected. If both are set, the test is verified and the waiver ignored.
- Only F can file a waiver: R cannot declare a bug untestable.

The orchestrator stores the attempt in the finding's `fix` key: `round`, `commit`, `files_touched`, `repro_test`, `test_waiver`, plus C's answer in `test_waiver.review` (`verdict`: `AGREE` or `DISAGREE`, and `reason`).

### Verification rules

| Check                                                                                       | On failure                                                                                                              |
| ------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------- |
| Report is valid JSON matching schema                                                        | Whole round marked `fixer_error`; worktree reset; stop and escalate                                                     |
| Every finding has exactly one result                                                        | Missing ones become `skipped_budget`                                                                                    |
| `files_touched` ⊆ `allowed_paths`, and matches `git diff --name-only` for the commit        | Commit reverted; finding back to `confirmed`; flagged in report                                                         |
| `repro_test` fails on parent commit, passes on fix commit (unless a `test_waiver` is filed) | Finding downgraded to `unverified_fix`; commit kept but flagged                                                         |
| `test_waiver` accepted by C (all waivers of a round batched into one critic call)           | DISAGREE: finding back to `confirmed`, C's reason passed to F if a round remains. On AGREE, it becomes `fixed_untested` |
| Neither test nor waiver, or incomplete waiver                                               | Finding flagged `unverified_fix`, without calling C                                                                     |
| Full test suite and pre-checks pass on worktree HEAD                                        | Bisect over F's commits; revert offending ones; mark findings `regression`                                              |

### Ledger transitions

```
confirmed ──F:fixed + verified──────────► fixed
confirmed ──F:fixed + waiver, C AGREE───► fixed_untested
confirmed ──F:fixed + waiver, C DISAGREE► confirmed
confirmed ──F:rejected / not_reproduced─► rejected (justification stored)
confirmed ──F:skipped_budget────────────► confirmed (carried to next round or report)
confirmed ──verification failed─────────► confirmed + flag (regression / unverified_fix)
```

- `rejected` findings are shown to R in the next round with F's justification. R may **reopen** one only by providing new evidence (a different failure scenario), which C must AGREE with. This prevents ping-pong between R and F.
- The orchestrator never merges or pushes. The result is the `review/<run-id>` branch plus a report; the human decides.

### `fix_mode`

- `batch` (default): one F call for all findings of the round. Cheaper (shared context), but one bad fix can contaminate others; mitigated by per-finding commits and bisect.
- `per_finding`: one F call per finding. Cleaner isolation, higher cost. Compared with `batch` in the evaluation ([variants](evaluation.md#configurations)).
