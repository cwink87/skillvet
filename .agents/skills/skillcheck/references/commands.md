# skillcheck command reference

Use this reference when you need exact flags, environment variables, exit codes, JSON shapes, eval/trigger manifest syntax, verification-script behavior, or compare judge details.

## Common CLI behavior

- Commands: `validate`, `lint`, `audit`, `review`, `eval`, `trigger`, `compare`, and `help`. There is no catch-all subcommand and no `completion` command.
- Every positional path is a skill directory containing SKILL.md. There is no recursive discovery, no stdin input, and no direct SKILL.md file argument. `review`, `eval`, and `trigger` take exactly one path; `compare` takes exactly two (`<current> <baseline>`).
- Persistent flags: `--json`, `-q`/`--quiet`, `--no-color`, `-h`/`--help`; `--version` is root-only. Local flags and paths are order-independent after the subcommand; `--` terminates flags. Reports go to stdout; usage errors to stderr. `--json` prints one compact JSON object plus newline, is never colored, and is not suppressed by `-q`. Color requires no `--no-color`, empty/unset `NO_COLOR`, and (`FORCE_COLOR` non-empty non-`0` or TTY with `TERM != dumb`). Help/version are never colored. Exit precedence: `2` usage/config > `3` input/provider > `1` findings/failures > `0` success. Help/version exit `0`; no arguments prints concise help and exits `2`.

## validate

`skillcheck validate <path>...` checks the agentskills.io specification.

- Hard requirements are errors and make a result invalid; selected recommendations are warnings and never affect validity or exit code.
- Exit codes: `0` all valid (warnings allowed), `1` validation errors and no I/O failures, `2` usage error, `3` I/O failure (missing path, not a directory, unreadable SKILL.md), with `3` taking precedence over `1`.
- Human output: `<path>: valid` or `<path>: invalid`, then `  error: <message>` and `  warning: <message>` lines (errors before warnings). Results preserve argument order and duplicate paths are reported each time.
- JSON shape: `{"valid":bool,"results":[{"path":"...","valid":bool,"errors":[{"code":"...","message":"..."}],"warnings":[{"code":"...","message":"..."}]}]}`. `results`, `errors`, and `warnings` are always arrays.

Key hard rules:

- Required file is exactly SKILL.md; frontmatter is YAML between `---` delimiter lines and must be a mapping.
- Allowed fields are only `name`, `description`, `license`, `compatibility`, `metadata`, and `allowed-tools`; unknown fields are errors.
- `name`: 1–64 characters, only `a-z`, `0-9`, `-`, no leading/trailing hyphen, no `--`, and must equal the parent directory name. ASCII only.
- `description`: required non-empty string, at most 1024 characters.
- `license`: optional string.
- `compatibility`: optional string, 1–500 characters.
- `metadata`: optional mapping with string keys and string values; quote numeric/boolean-looking values.
- `allowed-tools`: optional string with at least one non-whitespace token; any whitespace separates tokens.
- Warnings include `skill-md-too-many-lines` (body >= 500 lines), `body-too-many-tokens` (estimated >= 5000), and reference hygiene (`reference-absolute`, `reference-escapes-root`, `reference-too-deep`, `reference-missing`, `reference-chain-too-deep`, `reference-cycle`, `reference-file-too-many-lines`, `reference-file-too-many-tokens`).

## lint and audit

`skillcheck lint <path>...` runs advisory authoring heuristics; `skillcheck audit <path>...` compares multiple explicit skill directories for corpus issues.

- Both require parseable frontmatter framing/YAML; field-level validation errors do not block them. Input failures print stderr errors, omit that path, continue other paths, and exit `3`.
- Exit codes: `0` findings allowed by default, `1` `--strict` with at least one finding, `2` usage error, `3` prerequisite/input failure (precedence over `1`).
- `lint` human output: `<path>: ok` or `<path>: N finding(s)`, then `  warning [<code>] (<confidence>): <message> (<evidence>)`.
- `lint` JSON: `{"results":[{"path":"...","findings":[{"code":"...","message":"...","confidence":"high|medium|low","evidence":"..."}]}]}`. Arrays are always arrays (`[]` when empty).
- `audit` human output: `audit: ok` or `audit: N finding(s)`, then `  warning [<code>] (<confidence>): <message> (<evidence>; skills: ...)`.
- `audit` JSON: `{"findings":[{"code":"...","message":"...","confidence":"high|medium|low","evidence":"...","skills":["..."]}]}`.
- `audit` checks: `duplicate-name`, `metadata-key-conflict`, `description-duplicate`, `description-similar` (Jaccard >= 0.6, at least 3 tokens), and `duplicate-trigger-phrase`. Duplicate paths are deduplicated by cleaned absolute path; skills are analyzed in sorted absolute-path order and display labels keep the first supplied path.
- `lint` checks include description quality (`description-too-short`, `description-missing-when`, `description-not-imperative`), body structure (`body-empty`, `body-missing-headings`, `body-missing-steps`, `body-missing-examples`, `body-missing-edge-cases`, `body-missing-grounding`, `body-missing-verification`, `body-missing-recovery`), script hygiene (`script-not-executable`, `script-missing-shebang`, `script-shell-missing-error-handling`, `script-missing-usage`), and reference focus (`reference-file-no-headings`, `reference-file-many-sections`, `reference-missing-load-guidance`). The grounding/verification/recovery/load-guidance checks use ASCII word-token prefix matching and are low-confidence advisory findings.

## review

`skillcheck review <path>` runs an opt-in LLM rubric review on exactly one skill directory.

- Provider config: `--base-url` (env `SKILLCHECK_LLM_BASE_URL`), `--model` (env `SKILLCHECK_LLM_MODEL`), `--api-key-file` (env fallback `SKILLCHECK_LLM_API_KEY`), `--timeout` (default `60s`), `--no-cache`, `--strict`. Flags override env; API key file content is trimmed and overrides the env key; no `Authorization` header is sent without a key. Secrets are never accepted as flags.
- Endpoint: trailing slash is trimmed; /chat/completions is appended unless already present. Request is `POST` JSON `{model, temperature: 0, messages: [system, user]}` with `Content-Type: application/json` and optional `Authorization: Bearer <key>`.
- The user message is the skill review bundle: manifest of all regular files sorted by relative path plus capped content of SKILL.md, referenced Markdown, and scripts text (64 KiB/file, 256 KiB total, UTF-8 rune-boundary truncation). The bundle excludes the absolute skill path.
- Prompt version `2` rubric IDs: `description-what-when`, `body-sections`, `compatibility-necessity`, `script-quality`, `reference-focus`, `split-advice`, `grounding-verification`, `scope-coherence`, `trigger-precision`, `recovery-gotchas`, `reference-load-guidance`. The last five were added in version 2 (grounding/verification guidance, coherent scope, trigger precision/near-misses, recovery/gotchas, and reference load guidance). License review is excluded.
- Model response must be strict JSON `{"findings":[{"rubric_id","severity","confidence","evidence","suggestion"}]}`; `severity` is `warning` or `info`, `confidence` is `high`, `medium`, or `low`, and evidence/suggestion must be non-empty. Unknown rubric/enum values or missing/null findings are provider/schema errors. Findings are deduplicated and sorted by rubric order, then evidence, suggestion, severity, confidence.
- Human output: `review: ok` or `review: N finding(s)`, then `  <severity> [<rubric_id>] (<confidence>): <suggestion> (<evidence>)`.
- JSON shape: `{"results":[{"path":"...","findings":[{"rubric_id":"...","severity":"warning|info","confidence":"high|medium|low","evidence":"...","suggestion":"..."}]}]}`.
- Exit codes: `0` review ran (findings allowed), `1` `--strict` and at least one finding, `2` usage/config error (missing/extra path, unknown flag, missing base URL/model, invalid timeout), `3` prerequisite/input/provider error (missing path, unparseable skill, unreadable API key file, network/HTTP/schema failure), with `3` taking precedence over `1`.
- Caching is on by default under `$XDG_CACHE_HOME/skillcheck/review` or `$HOME/.cache/skillcheck/review` (disabled if neither is set), keyed by prompt version, model, normalized base URL, and bundle JSON; prompt version `2` invalidates v1 entries. `--no-cache` disables reads/writes; corrupt entries are misses. With `--json`, pre-case exit-3 errors print `{"results":[]}`; exit-2 config errors print nothing to stdout.

## eval

`skillcheck eval <path>` runs LLM behavioral eval cases on exactly one skill directory.

- Manifest path: `<skill>/evals/evals.json` by default; `--evals <file>` overrides it (relative paths resolve against the current working directory). Input file paths are relative to the manifest's directory, so with the default manifest they live under `evals`.
- Provider flags/env match review, plus `--judge-model` (env `SKILLCHECK_LLM_JUDGE_MODEL`, defaults to execution model). No `--strict`, no cache.
- Repeat trials: `--runs N` (default `1`, >= 1); `--pass-threshold T` (default `1.0`, `0 < T <= 1`). `pass_rate` = passed runs / N; case passes when no error occurred and `pass_rate >= T`.
- Paired mode: `--paired` runs each case with the skill bundle and without it per run. Without-skill runs use the same user message/input/assertions/judge with system prompt `You are an AI agent completing a task. Answer the user's request. Return only the final answer.` and no bundle. Paired results include `without_skill`, `delta` (with pass rate minus without), `gain` (with passes, without fails), and `regression` (without passes, with fails). A paired case passes when the with-skill side passes and does not regress; any side/run error exits `3`.
- Default single-run output is unchanged. Extended output appears only when `--runs > 1` or `--paired`, adding per-case `pass_rate`, `runs`, (when paired) `paired`, plus top-level `summary` and `assertion_hygiene`.
- Manifest must be a valid UTF-8 JSON object with required non-empty `cases`; unknown top-level, case, and assertion fields are errors:

```json
{
  "cases": [
    {
      "id": "extract-invoice",
      "prompt": "Extract the invoice total from this text.",
      "expected_output": "42.00",
      "assertions": [
        {"type": "contains", "value": "42.00"}
      ],
      "input_files": ["inputs/invoice.txt"],
      "verify": ["./scripts/check-output.sh"]
    }
  ]
}
```

- Case fields: `id` required non-empty and unique; `prompt` required non-empty; `expected_output` optional non-empty; `assertions` optional array of `{type, value}` with `type` in `contains`, `not_contains`, `regex`, `exact` (non-empty value, Go regexp for `regex`); `input_files` optional array of non-empty relative paths; `verify` optional non-empty argv string array (no shell). Each case needs at least one assertion or `expected_output`.
- Input files must be relative, must not escape the manifest directory lexically, and must be readable regular UTF-8 text without NUL bytes. Caps: 65,536 bytes per file and 262,144 bytes total per case, truncated on a UTF-8 rune boundary with `truncated: true` when bytes are omitted.
- Manifest parse/schema errors abort before any provider call and exit `3`. Per-case input-file, execution-provider, judge, and verification errors are recorded on the case; remaining cases continue; final exit is `3` (precedence over case failures `1`).
- Execution system message contains instructions plus the review bundle JSON, excluding the eval manifest and all case input files so expected outputs, assertions, and inputs are not sent as skill content. User message is compact JSON `{"prompt":"...","input_files":[{"path":"...","content":"...","truncated":false}]}`. Execution is single-turn, temperature `0`, no tools, no skill script execution.
- Assertions run in manifest order against raw output and all must pass. The judge runs when `expected_output` is present and execution succeeded, even if assertions failed; it uses the judge model and strict JSON response `{"passed":bool,"reason":"...","evidence":"..."}` with non-empty reason and evidence. A case passes only when all assertions pass and (when run) the judge passes.
- Optional verification scripts: a case may declare `verify` as a non-empty argv string array. It is never executed unless `--allow-verify-scripts` is passed; otherwise eval exits `2` before any provider call. When allowed, each run executes the argv without a shell in the skill root, with raw model output on stdin, `SKILLCHECK_CASE_ID` in the environment, and `--timeout` per command. Exit 0 passes; nonzero exit fails the run (`verify failed: exit code <N>`); start failure/timeout is a run error (exit `3`). Results include a `verify` object when verification ran: `{command, passed, exit_code, stdout, stderr, error}` (stdout/stderr capped at 65,536 bytes). A run passes only when assertions, verification (when configured), and judge (when configured) all pass. `compare` ignores `verify` fields.
- Human output: `eval: ok` when all pass, otherwise `eval: <passed>/<total> cases passed`, followed by one line per case in manifest order: `  pass <id>`, `  fail <id>: <reason>`, or `  error <id>: <error>`. Failure reasons join `assertion <type> failed: <value>`, `verify failed: exit code <N>`, and `judge failed: <reason>` with `; `. Extended non-paired lines use `(passed/total runs)`; paired lines use `(with w/N, without wo/N[, regression])`; when the manifest has assertions, an `assertion hygiene: N always_pass, N always_fail, N mixed, N unverifiable` line is appended.
- JSON shape (default single-run): `{"results":[{"path":"...","cases":[{"id":"...","passed":bool,"output":"...","assertions":[{"type":"...","value":"...","passed":bool}],"judge":{"passed":bool,"reason":"...","evidence":"..."}|null,"error":"...","duration_ms":123,"usage":{"prompt_tokens":0,"completion_tokens":0,"total_tokens":0}}]}]}`. `results`, `cases`, `assertions` are arrays; `judge` is object or `null`; `error` is a string; `duration_ms` is non-negative wall-clock ms; `usage` aggregates execution and judge tokens (zeros when omitted). Pre-case exit-3 errors print `{"results":[]}`; exit-2 errors print nothing to stdout.
- Extended JSON adds per-case `pass_rate`, `runs` (each with `passed`, `output`, `assertions`, `judge`, `error`, `duration_ms`, `usage`), and when paired `paired` (`without_skill` + `runs`, `delta`, `regression`, `gain`); top-level `summary` (`total_cases`, `passed_cases`, `failed_cases`, `error_cases`, `total_runs`, `passed_runs`, `failed_runs`, `error_runs`, `pass_rate`, `duration_ms`, `usage`, plus paired `with_skill`/`without_skill` side summaries, `delta`, `regressions`, `gains`); top-level `assertion_hygiene` (`[]` when no assertions), entries `{case_id, index, type, value, passed, failed, errors, status}` with status `always_pass`, `always_fail`, `mixed`, or `unverifiable`.
- Exit codes: `0` all cases pass, `1` case failures/regressions and no case errors, `2` usage/config error (including a `verify` field without `--allow-verify-scripts`), `3` prerequisite/input/provider/judge/verification error (precedence over `1`).

## trigger

`skillcheck trigger <path>` evaluates whether a model activates a skill from its `name` and `description` only (no body, references, or scripts) for labeled queries.

- Manifest path: `<skill>/evals/triggers.json` by default; `--evals <file>` overrides it. Strict JSON object with required non-empty `cases`; unknown fields are errors:

```json
{
  "cases": [
    {"id": "pdf-invoice", "query": "Extract line items from this PDF", "should_trigger": true, "split": "train"},
    {"id": "write-poem", "query": "Write a haiku about rain", "should_trigger": false, "split": "validation"}
  ]
}
```

- `id` required non-empty and unique; `query` required non-empty; `should_trigger` required boolean; optional `split` is exactly `train` or `validation`.
- Provider flags/env match eval; no `--judge-model`, no cache. `--runs N` default `1`; `--pass-threshold T` default `0.5` (`0 < T <= 1`).
- Each case runs N times; request is `POST /chat/completions` with `temperature: 0` and system prompt requiring strict JSON `{"trigger":true|false,"reason":"..."}`; user message is compact JSON `{"name","description","query"}`.
- `trigger_rate = triggered runs / N`; positive cases pass when `trigger_rate >= T`, negative cases pass when `trigger_rate < T`.
- Any run/provider/schema error makes the case error and exits `3` (precedence over `1`).
- Human output: `trigger: ok` or `trigger: <passed>/<total> cases passed`, then per case `  pass|fail <id> (<triggered>/<runs> triggered, <positive|negative>[, <split>])` or `  error <id>: <error>`.
- JSON shape: `{"results":[{"path":"...","cases":[{"id":"...","should_trigger":bool,"split":"train|validation|","passed":bool,"trigger_rate":1.0,"error":"","runs":[{"triggered":bool,"reason":"...","error":"","duration_ms":12,"usage":{...}}]}],"summary":{"total_cases":1,"passed_cases":1,"failed_cases":0,"error_cases":0,"total_runs":1,"triggered_runs":1,"error_runs":0,"positive_cases":1,"positive_passed":1,"positive_trigger_rate":1.0,"negative_cases":0,"negative_passed":0,"negative_trigger_rate":0.0,"splits":[{"split":"train","cases":1,"passed":1,"runs":1,"triggered_runs":1,"trigger_rate":1.0}]}}]}`.
- `results`, `cases`, `runs`, `splits` are arrays; `split` is `""` when absent; `splits` has present splits in order `train`, `validation`, `unsplit`. Positive/negative rates are triggered runs over total runs in that group (0 when none). Pre-case exit-3 errors print `{"results":[]}`; exit-2 errors print nothing to stdout.
- Exit codes: `0` all cases pass, `1` at least one case missed its threshold and no case errors, `2` usage/config error, `3` prerequisite/input/provider/schema error (precedence over `1`).

## compare

`skillcheck compare <current> <baseline>` runs eval cases against two skill directories and uses a blind LLM judge to compare anonymous outputs without revealing version identity.

- Eval manifest defaults to `<current>/evals/evals.json`; `--evals <file>` overrides it. Same case/input schema as eval; `verify` fields are ignored and never executed.
- Provider flags/env match eval, including `--judge-model` (env `SKILLCHECK_LLM_JUDGE_MODEL`, default execution model); no cache.
- Per case, current executes first then baseline, each with its own skill bundle and the same user message. Deterministic assertions are evaluated per side (`passed` is true when all assertions pass; vacuous true with none).
- Blind judge labels are deterministic by case index: even index maps `A=current, B=baseline`; odd index maps `A=baseline, B=current`. The mapping is never sent to the judge. Judge user message is compact JSON `{"prompt","output_a","output_b"}` plus `expected_output` when present, with no skill names/paths/version labels. Judge response must be strict JSON `{"winner":"A"|"B"|"tie","reason":"...","evidence":"..."}` with non-empty reason/evidence; winners map back to `current`/`baseline`/`tie`.
- Human output: `compare: current <C>, baseline <B>, ties <T>` plus `, errors <E>` when > 0, then per case `  current|baseline|tie <id>: <reason>` or `  error <id>: <error>`.
- JSON shape: `{"current":"...","baseline":"...","cases":[{"id":"...","current":{"passed":bool,"output":"...","assertions":[...],"duration_ms":10,"usage":{...}},"baseline":{"passed":bool,"output":"...","assertions":[...],"duration_ms":11,"usage":{...}},"winner":"current|baseline|tie|","reason":"...","evidence":"...","error":""}],"summary":{"total_cases":1,"current_wins":1,"baseline_wins":0,"ties":0,"error_cases":0}}`.
- `cases` and side `assertions` are arrays; `winner` is `current`, `baseline`, `tie`, or `""` on error. Pre-case exit-3 errors print this shape with `cases: []` and zeroed summary; exit-2 errors print nothing to stdout.
- Exit codes: `0` comparison ran without case errors (regardless of wins/ties), `2` usage/config error, `3` prerequisite/input/provider/judge error.
