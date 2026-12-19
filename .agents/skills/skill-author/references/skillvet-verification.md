# skillvet verification guide

Read this during authoring verification, before running `skillvet`, or when diagnosing its command results. `skillvet` validates Agent Skills directories against the agentskills.io specification and provides separate lint, corpus audit, LLM review, behavioral eval, trigger, and comparison commands.

## Locate the binary and paths

- Prefer `skillvet` on `PATH`. Inside the skillvet repository, run `mise run build` and use the repo-local skillvet binary.
- Every positional path is a skill directory containing SKILL.md; there is no recursive discovery and no SKILL.md file argument.
- `validate`, `lint`, and `audit` accept one or more directories. `review`, `eval`, and `trigger` take exactly one. `compare` takes exactly two: `<current> <baseline>`.
- Reports go to stdout; usage/config errors go to stderr. `--json` prints compact machine-readable JSON, is never colored, and is not suppressed by `-q`/`--quiet`. Use `--` to stop flag parsing.
- Persistent flags work before or after the subcommand: `--json`, `-q`/`--quiet`, `--no-color`, `-h`/`--help`. `--version` is root-only.

## Command selection

| Command | Purpose | Network | Key flags |
|---|---|---|---|
| `validate <path>...` | Spec compliance; run first | No | `--json`, `-q` |
| `lint <path>...` | Advisory authoring heuristics | No | `--strict`, `--json` |
| `audit <path>...` | Cross-skill corpus hygiene | No | `--strict`, `--json` |
| `review <path>` | LLM rubric review | Yes, opt-in | `--strict`, `--no-cache`, LLM flags |
| `eval <path>` | LLM behavioral eval cases | Yes, opt-in | `--runs`, `--pass-threshold`, `--paired`, `--allow-verify-scripts`, `--evals`, `--judge-model`, LLM flags |
| `trigger <path>` | LLM activation test from name/description | Yes, opt-in | `--runs`, `--pass-threshold`, `--evals`, LLM flags |
| `compare <current> <baseline>` | Blind LLM A/B comparison on eval cases | Yes, opt-in | `--evals`, `--judge-model`, LLM flags |

## Shared LLM configuration

LLM commands are `review`, `eval`, `trigger`, and `compare`. A network call is made only after a base URL and model are configured.

- Connection flags: `--base-url`, `--model`, `--judge-model` (eval/compare only), `--timeout` (default `1m`), `--llm-config <file>`, `--thinking-level`, `--api-key-file`.
- Environment fallbacks: `SKILLVET_LLM_BASE_URL`, `SKILLVET_LLM_MODEL`, `SKILLVET_LLM_JUDGE_MODEL`, `SKILLVET_LLM_TIMEOUT`, `SKILLVET_LLM_CONFIG`, `SKILLVET_LLM_THINKING_LEVEL`, `SKILLVET_LLM_API_KEY`.
- Precedence is explicit flag > environment > config file > default. `--api-key-file` (plain text, trimmed) overrides `SKILLVET_LLM_API_KEY`. Never put API keys in CLI flags or config fields.
- `--llm-config` / `SKILLVET_LLM_CONFIG` loads strict JSON connection defaults, custom headers, request extensions, model overrides, and thinking-level overlays. Header values expand `$NAME`, `${NAME}`, and `$$` fail-closed and never execute `!command`; request bodies remain literal. Reserved request fields (`model`, `messages`, `temperature`, `stream`) and sensitive headers (`Authorization`, `Content-Type`) are rejected before provider calls.
- `--thinking-level` / `SKILLVET_LLM_THINKING_LEVEL` / config `thinkingLevel` accepts exact lowercase `off`, `minimal`, `low`, `medium`, `high`, `xhigh`, or `max`. Unset applies no overlay; config overlays merge base global → base model → selected-level global → selected-level model.
- Invalid config/schema exits `2`; missing or unreadable config/key files exit `3`. Provider HTTP errors omit response bodies to avoid exposing credentials or request data.
- `review` caches enabled entries under `$XDG_CACHE_HOME/skillvet/review` or `$HOME/.cache/skillvet/review`; keys exclude API keys and include canonical effective headers/request/thinking overlays. Use `--no-cache` for a fresh call. `eval`, `trigger`, and `compare` do not cache.

## Trigger manifest: evals/triggers.json

`skillvet trigger <path>` reads <path>/evals/triggers.json by default; `--evals <file>` overrides it. Unknown fields are errors.

```json
{
  "cases": [
    {"id": "positive-1", "query": "A realistic request that should activate the skill", "should_trigger": true, "split": "train"},
    {"id": "negative-1", "query": "A near-miss request that should not activate it", "should_trigger": false, "split": "validation"}
  ]
}
```

- `id` and `query` are required non-empty strings; `should_trigger` is required boolean; optional `split` is exactly `train` or `validation`.
- Requests send only `name`, `description`, and `query` to the model; no body, references, or scripts.
- `--runs` defaults to `1`; `--pass-threshold` defaults to `0.5` (`0 < T <= 1`). `trigger_rate` = triggered runs / runs. Positive cases pass when `trigger_rate >= T`; negative cases pass when `trigger_rate < T`.
- Any case/provider/schema error exits `3`, taking precedence over failures (`1`).

## Eval manifest: evals/evals.json

`skillvet eval <path>` reads <path>/evals/evals.json by default; `--evals <file>` overrides it. `compare` reads <current>/evals/evals.json by default. Unknown top-level, case, and assertion fields are errors.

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

- Case fields: required unique non-empty `id` and `prompt`; optional non-empty `expected_output`; optional `assertions` array of `{type, value}` with type in `contains`, `not_contains`, `regex` (Go regexp), `exact`; optional `input_files`; optional non-empty `verify` argv string array. Each case needs at least one assertion or `expected_output`.
- `input_files` paths are relative to the manifest directory, must not escape it lexically, must be readable UTF-8 text without NUL bytes, and are capped at 65,536 bytes per file and 262,144 bytes total per case (truncated at a UTF-8 boundary with `truncated: true`).
- `eval --runs N --pass-threshold T` repeats each case N times; `pass_rate = passed runs / N`; a case passes when no error occurred and `pass_rate >= T` (default `T = 1.0`).
- `--paired` runs each case with and without the skill bundle. Extended output adds `pass_rate`, `runs`, `paired` (`without_skill`, `delta`, `gain`, `regression`), top-level `summary`, and `assertion_hygiene`. A paired case passes when the with-skill side passes and does not regress.
- `verify` is never executed unless `--allow-verify-scripts` is passed; otherwise eval exits `2` before any provider call. When allowed, argv runs without a shell in the skill root with raw model output on stdin, `SKILLVET_CASE_ID` set, and `--timeout` per command. Exit 0 passes; nonzero fails the run; start/timeout errors are case errors (exit `3`). `compare` ignores `verify`.
- Eval packs the skill bundle into the system message, excluding the eval manifest and case input files. The judge runs when `expected_output` is present and must return strict JSON `{passed, reason, evidence}`.
- `assertion_hygiene` entries are `always_pass`, `always_fail`, `mixed`, or `unverifiable` per assertion. `duration_ms` and aggregate `usage` (prompt/completion/total tokens) are reported.
- `compare` uses deterministic assertions per side and anonymously labels outputs `A`/`B` by case index parity (even: A=current/B=baseline; odd: reversed). The judge returns `{winner, reason, evidence}` mapped back to `current`, `baseline`, or `tie`.

## Exit codes and JSON quick reference

Exit precedence is `2` (usage/config) > `3` (input/provider/error) > `1` (findings/failures) > `0` (success).

| Command | Exit codes |
|---|---|
| `validate` | `0` valid (warnings allowed), `1` validation errors, `2` usage, `3` I/O (precedence over `1`) |
| `lint` / `audit` | `0` ran (findings allowed), `1` `--strict` and findings, `2` usage, `3` input/I/O (precedence over `1`) |
| `review` | `0` ran (findings allowed), `1` `--strict` and findings, `2` usage/config, `3` input/provider (precedence over `1`) |
| `eval` | `0` all pass, `1` case failures/regressions, `2` usage/config (including `verify` without approval), `3` input/provider/judge/verify error (precedence over `1`) |
| `trigger` | `0` all pass, `1` case threshold misses, `2` usage/config, `3` input/provider/schema error (precedence over `1`) |
| `compare` | `0` ran without case errors (regardless of wins/ties), `2` usage/config, `3` input/provider/judge error |

- `validate` JSON: `{"valid":bool,"results":[{"path","valid","errors":[{"code","message"}],"warnings":[...]}]}`. Warnings include long body/tokens and reference hygiene issues.
- `lint` JSON: `results[].findings[]` with `code`, `message`, `confidence` (`high|medium|low`), `evidence`. Checks cover description quality, body structure (`grounding`, `verification`, `recovery`), script hygiene, and reference focus/load guidance.
- `audit` JSON: `findings[]` with `code`, `message`, `confidence`, `evidence`, `skills`. Checks include duplicate names, metadata conflicts, duplicate/similar descriptions, and duplicate trigger phrases; duplicate paths dedupe by cleaned absolute path.
- `review` JSON: `results[].findings[]` with `rubric_id`, `severity` (`warning|info`), `confidence`, `evidence`, `suggestion`. Rubrics include description-what-when, body-sections, compatibility-necessity, script-quality, reference-focus, split-advice, grounding-verification, scope-coherence, trigger-precision, recovery-gotchas, and reference-load-guidance. License review is excluded.
- `eval` JSON default: `results[].cases[]` with `id`, `passed`, `output`, `assertions`, `judge`, `error`, `duration_ms`, `usage`. Extended adds `pass_rate`, `runs`, `paired`, `summary`, `assertion_hygiene`.
- `trigger` JSON: `results[].cases[]` with `id`, `should_trigger`, `split`, `passed`, `trigger_rate`, `error`, `runs`; plus `summary` with positive/negative/split rates.
- `compare` JSON: `current`, `baseline`, `cases[]` (`current`, `baseline`, `winner`, `reason`, `evidence`, `error`), and `summary` (`total_cases`, `current_wins`, `baseline_wins`, `ties`, `error_cases`).
- With `--json`, pre-case exit-3 errors for `review`/`eval`/`trigger` print `{"results":[]}`; `compare` prints its shape with `cases: []` and zeroed summary. Exit-2 errors print nothing to stdout.

## Recovery by finding

- **`validate` exits 1:** read each `error:` code/message and fix frontmatter, naming, directory, metadata typing, compatibility length, or allowed-tools. Warnings do not affect validity. Exit 3 means path missing, not a directory, or unreadable SKILL.md; pass explicit skill directories.
- **`lint` reports findings:** treat them as advisory heuristics. Sparse body findings usually mean adding explicit grounding, verification, recovery, and reference-load guidance or cutting low-value prose. Reference findings mean reducing nesting/lines/tokens or naming when to read a file. Script findings mean adding executable mode, shebang, usage, and error handling—or removing unnecessary scripts. The mechanical checks are `script-not-executable`, `script-missing-shebang`, `script-missing-usage`, and `script-shell-missing-error-handling`; they do not verify invocation docs, fallback guidance, or dependency declarations, so keep those in SKILL.md and `compatibility`.
- **`audit` reports collisions:** duplicate names/metadata/descriptions/triggers mean overlapping or duplicate skills. Differentiate intent and scope, or restructure/split; do not merely reword colliding descriptions.
- **`trigger` exits 1:** inspect per-case `trigger_rate` and reasons. Use train failures to fix missing contexts/exclusions, recheck description length, and select by validation; if train/validation diverge or scope overlap is real, restructure. Exit 3 is a manifest/provider/schema/input error; read stderr and check JSON schema and provider settings.
- **`eval` exits 1:** inspect failed assertions, `judge`, `runs`, paired `delta`/`gain`/`regression`, and `assertion_hygiene`. Fix the skill or the expectations; remove always-pass assertions, investigate always-fail assertions, and read outputs/transcripts. Exit 3 is an input/provider/judge/verify error recorded on the case; check manifest paths, provider config, and timeout. Exit 2 with `verify` means `--allow-verify-scripts` was omitted. `compare` ignores `verify`, so test bundled scripts directly as well.
- **`review` exits 1:** findings were emitted under `--strict`; inspect each `rubric_id`, evidence, and suggestion and fix or report them. Exit 3 is input/provider/schema failure; retry with `--no-cache` if a cached result is suspected or the model needs a fresh response. Exit 2 is usage/config (provider, timeout, config schema, header interpolation, thinking level).
- **`compare` reports a baseline win or tie:** exit 0 is normal; inspect `winner`, `reason`, `evidence`, and both sides' outputs/assertions to decide whether current regressed. Exit 3 means a case/provider/judge error; check `cases[].error` and provider settings.
- **Any LLM command fails:** validate `--llm-config` / `SKILLVET_LLM_CONFIG` strict JSON, header interpolation, reserved fields, sensitive headers, thinking-level names/overlays, timeout values, API-key file readability, base URL, and model. Config failures happen before provider calls. Provider HTTP error messages omit response bodies, so inspect the operation/status and retry only after correcting the request.
