---
name: skillvet
description: Use this skill when validating, linting, auditing, reviewing, evaluating, trigger-testing, or comparing Agent Skills directories with the skillvet CLI—including checking SKILL.md frontmatter, fixing validation errors, running heuristic or corpus checks, requesting LLM rubric review, running eval cases, testing trigger precision from name/description, blind-comparing skill versions, or configuring LLM providers, request extensions, thinking levels, or review cache behavior. Trigger for requests like "validate this skill", "lint my skill", "audit these skills", "review this skill with skillvet", "run evals for this skill", "test triggers for this skill", "compare these skill versions", or "configure skillvet LLM settings". Do NOT trigger for authoring a new skill from scratch, general Go development, or code review unrelated to Agent Skills; use the idea-to-implementation skill for spec-driven feature work instead.
---

# Use skillvet for Agent Skills

Use the `skillvet` CLI to validate, lint, audit, review, evaluate, trigger-test, and compare Agent Skills directories. Treat command output and exit codes as the source of truth; do not infer validity from prose or partial output.

## Workflow

1. **Locate the binary.** Prefer `skillvet` on `PATH`. Inside the skillvet repository, build it with `mise run build` and use ./skillvet.
2. **Ground the target.** Identify explicit skill directories (each contains SKILL.md). Do not recurse into subdirectories and do not pass a SKILL.md file path. Choose the command that matches the request:
   - `validate` — spec compliance; run this first.
   - `lint` — advisory authoring heuristics.
   - `audit` — cross-skill corpus hygiene.
   - `review` — opt-in LLM rubric review.
   - `eval` — LLM behavioral cases with repeat trials, paired mode, optional judge, and optional verification scripts.
   - `trigger` — opt-in LLM activation check using name/description metadata only.
   - `compare` — opt-in blind LLM comparison of two skill versions using eval cases.
3. **Validate first.** Run `skillvet validate <path>...`. Fix all `error:` findings; warnings never fail validation. Re-run until exit `0` unless the user only asked for a report.
4. **Run the requested deeper check.** Use `--json` when parsing results. Use `--strict` only for `lint`, `audit`, or `review` when the user wants a gate. Never treat advisory findings as validation failures. Pass `--allow-verify-scripts` only when the user explicitly approves executing case-level verification commands.
5. **Verify and report.** Capture the exit code, stdout, and stderr. Report the exact command, exit code, and finding codes. If you edited files, re-run the same command and show the new result. Do not edit the target skill unless the user asked you to fix it.

## Working example

```sh
# Build once inside the skillvet repository.
mise run build

# Validate first; use JSON when another step will parse the result.
./skillvet validate --json ./my-skill
./skillvet lint --json ./my-skill
./skillvet audit --json ./skill-a ./skill-b

# Opt-in LLM review with an OpenAI-compatible endpoint or shared config.
./skillvet review --base-url http://localhost:11434/v1 --model qwen2.5:14b-instruct --json ./my-skill
./skillvet review --llm-config ./llm-config.json --thinking-level high --json ./my-skill

# Behavioral eval cases from <skill>/evals/evals.json.
./skillvet eval --base-url http://localhost:11434/v1 --model qwen2.5:14b-instruct --json ./my-skill
./skillvet eval --runs 3 --pass-threshold 0.67 --base-url http://localhost:11434/v1 --model qwen2.5:14b-instruct --json ./my-skill
./skillvet eval --paired --base-url http://localhost:11434/v1 --model qwen2.5:14b-instruct --json ./my-skill

# Trigger cases from <skill>/evals/triggers.json.
./skillvet trigger --base-url http://localhost:11434/v1 --model qwen2.5:14b-instruct --json ./my-skill

# Blind comparison of current and baseline versions using current's eval cases.
./skillvet compare --base-url http://localhost:11434/v1 --model qwen2.5:14b-instruct --json ./current-skill ./baseline-skill
```

## Gotchas

- `validate` exits `0` when valid (warnings allowed), `1` for validation errors, `2` for usage errors, and `3` for I/O failures. I/O failures take precedence over validation errors.
- The required file is exactly SKILL.md; lowercase skill.md is invalid. The `name` must match the parent directory name. Unknown frontmatter fields are errors, `metadata` values must be quoted strings, `compatibility` must be 1–500 characters, and `allowed-tools` must contain at least one non-whitespace token.
- `lint`, `audit`, and `review` exit `0` with findings unless `--strict` is passed (`1`). Input/prerequisite/provider errors exit `3` and take precedence over `1`. Field-level validation errors do not block these commands.
- `audit` and `validate` do not recurse; pass every skill directory explicitly. Duplicate paths in `audit` are deduplicated by cleaned absolute path.
- `review`, `eval`, and `trigger` accept exactly one skill directory; `compare` accepts exactly two (`<current> <baseline>`). No network call is made unless base URL and model are configured. Flags override environment variables. API keys belong in a plain text `--api-key-file` (trimmed) or `SKILLVET_LLM_API_KEY`, never a CLI flag.
- `review` uses prompt version `2` with 11 rubrics (v1's six plus `grounding-verification`, `scope-coherence`, `trigger-precision`, `recovery-gotchas`, and `reference-load-guidance`). It appends /chat/completions unless the base URL already ends with it. Findings are advisory by default; caching is on by default under the XDG cache; cache keys include canonical effective custom headers and request extensions (API keys excluded), and all pre-customization cache keys are ignored. Pass `--no-cache` for a fresh provider call. License review is excluded.
- `review`, `eval`, `trigger`, and `compare` share `--llm-config <file>` / `SKILLVET_LLM_CONFIG` for strict JSON connection defaults, custom headers, request extensions, and exact-model overrides. Precedence is flags > `SKILLVET_LLM_*`/`SKILLVET_LLM_TIMEOUT` > config > defaults; keys stay in `--api-key-file`/`SKILLVET_LLM_API_KEY`. Header values expand `$NAME`/`${NAME}`/`$$` fail-closed and never execute `!command`; body values stay literal; reserved request fields and sensitive headers are rejected before provider calls. Invalid config exits `2`; missing/unreadable config files exit `3`.
- `--thinking-level` / `SKILLVET_LLM_THINKING_LEVEL` / config `thinkingLevel` selects `off`, `minimal`, `low`, `medium`, `high`, `xhigh`, or `max` (flag > env > config; unset means no overlay). Config `thinkingLevels` maps (global and per-model) overlay request extensions in order: base global → base model → global level → model level; headers are unchanged. Overlays apply to execution/judge calls and to effective review cache keys. No Pi import/runtime or implicit thinking default is used.
- `eval` reads `<skill>/evals/evals.json` by default (`--evals` overrides). Input file paths are relative to the eval manifest's directory, so with the default manifest they live under `evals`. Manifest/schema errors abort before any provider call; per-case input, provider, judge, and verification errors are recorded on that case, remaining cases continue, and the final exit is `3`. Eval never caches.
- `eval` repeat trials use `--runs N` and `--pass-threshold T` (default `1.0`); a case passes when no error occurred and `pass_rate >= T`. `--paired` runs each case with and without the skill bundle and reports `delta`, `gain`, and `regression`; a paired case fails on regression. Extended human/JSON fields appear only when `--runs > 1` or `--paired`; default single-run output is unchanged.
- Eval case `verify` is a no-shell argv array. It is never executed unless `--allow-verify-scripts` is passed; without the flag, eval exits `2` before provider calls. With the flag, each run executes argv in the skill root with raw model output on stdin, `SKILLVET_CASE_ID` set, and `--timeout` per command. Exit 0 passes, nonzero fails the run, and start/timeout errors are case errors (exit `3`). `compare` ignores `verify`.
- `trigger` reads `<skill>/evals/triggers.json` by default (`--evals` overrides). Each case has a `query`, required `should_trigger`, and optional `split` (`train` or `validation`). Requests send only name, description, and query. `--runs` defaults to `1` and `--pass-threshold` to `0.5`; positive cases pass at `trigger_rate >= T`, negative cases at `trigger_rate < T`. Any run/provider/schema error exits `3` over `1`.
- `compare` reads eval cases from `<current>/evals/evals.json` by default (`--evals` overrides), runs current then baseline per case with deterministic assertions, then uses a blind judge with anonymous `A`/`B` labels: even index maps `A=current`, `B=baseline`; odd index maps `A=baseline`, `B=current`. The mapping is never sent to the judge; winners map back to `current`, `baseline`, or `tie`. Exit `0` when the comparison ran without case errors regardless of wins or ties; `2` usage/config; `3` input/provider/judge error. `--judge-model` / `SKILLVET_LLM_JUDGE_MODEL` defaults to the execution model.
- `--json` output is never colored and is not suppressed by `-q/--quiet`. Persistent flags (`--json`, `-q`, `--no-color`) work before or after the subcommand; local flags and paths are order-independent after the subcommand. Use `--` to terminate flag parsing.
- With `--json`, pre-case exit-3 errors print `{"results":[]}` for `review`, `eval`, and `trigger`; `compare` prints `{"current":"<current>","baseline":"<baseline>","cases":[],"summary":{...zeros}}`. Exit-2 usage/config errors print nothing to stdout. Check stderr for the error message.

## Recovery

- **`validate` exits `1`:** fix the reported error codes (name, description, unknown field, metadata type, reference issues). Warnings such as long body or missing reference do not fail validation.
- **`lint` reports sparse-body or reference findings:** add explicit guidance on reading/identifying inputs, verifying outputs, failure recovery, or when to load referenced files. These low-confidence heuristics are advisory.
- **Any command exits `3`:** read stderr first. For `validate`, check path existence, directory type, and SKILL.md readability. For `review`/`eval`/`trigger`/`compare`, check base URL, model, API key file, network, timeout, provider schema, manifest, and input files.
- **`review`, `eval`, `trigger`, or `compare` reports schema/provider errors:** the model returned invalid JSON or failed the required schema. Provider HTTP errors include the operation and status but omit response bodies to avoid echoing sensitive data. Use a more instruction-following model, inspect the raw error, and retry; do not silently ignore the failure.
- **An LLM command exits `2` or `3` because of config:** check `--llm-config`/`SKILLVET_LLM_CONFIG`, JSON schema, header `$NAME` interpolation, reserved request fields, sensitive headers, thinking-level names/overlays, timeout values, and API-key file readability. Config failures occur before any provider call.
- **`lint`/`audit`/`review` exit `1`:** findings were emitted. Fix them or report them; rerun without `--strict` if the user only wanted advisory output.
- **`eval` exits `1`:** at least one case failed its threshold or regressed in paired mode. Inspect `output`, `assertions`, `judge`, `runs`, `paired`, and `assertion_hygiene` in `--json` output; remove always-pass assertions, investigate always-fail assertions, and focus on mixed ones. Fix the skill or the eval expectations and rerun.
- **`trigger` exits `1`:** at least one case missed its trigger-rate threshold. Inspect per-case `trigger_rate` and run reasons; refine the skill name/description or the labeled trigger cases and rerun.
- **`compare` reports a baseline win:** inspect `reason`, `evidence`, and each side's `assertions`/`output`; the judge saw only anonymous outputs, so use the mapped winner and per-side results to decide whether the current skill improved or regressed. `compare` itself still exits `0` unless a case errored.

## Reference

Read [references/commands.md](references/commands.md) when you need exact flags, environment variables, exit codes, JSON schemas, eval/trigger manifest syntax, verification-script behavior, or compare judge details. Read [references/llm-config.md](references/llm-config.md) when you need LLM configuration schema, precedence, header interpolation, model overrides, error rules, or review cache-key details.
