---
name: skillcheck
description: Use this skill when validating, linting, auditing, reviewing, or evaluating Agent Skills directories with the skillcheck CLI—including checking SKILL.md frontmatter, fixing validation errors, running heuristic or corpus checks, requesting LLM rubric review, or running eval cases. Trigger for requests like "validate this skill", "lint my skill", "audit these skills", "review this skill with skillcheck", or "run evals for this skill". Do NOT trigger for authoring a new skill from scratch, general Go development, or code review unrelated to Agent Skills; use the idea-to-implementation skill for spec-driven feature work instead.
---

# Use skillcheck for Agent Skills

Use the `skillcheck` CLI to validate, lint, audit, review, and evaluate Agent Skills directories. Treat command output and exit codes as the source of truth; do not infer validity from prose or partial output.

## Workflow

1. **Locate the binary.** Prefer `skillcheck` on `PATH`. Inside the skillcheck repository, build it with `mise run build` and use ./skillcheck.
2. **Ground the target.** Identify explicit skill directories (each contains SKILL.md). Do not recurse into subdirectories and do not pass a SKILL.md file path. Choose the command that matches the request:
   - `validate` — spec compliance; run this first.
   - `lint` — advisory authoring heuristics.
   - `audit` — cross-skill corpus hygiene.
   - `review` — opt-in LLM rubric review.
   - `eval` — single-run LLM behavioral cases.
3. **Validate first.** Run `skillcheck validate <path>...`. Fix all `error:` findings; warnings never fail validation. Re-run until exit `0` unless the user only asked for a report.
4. **Run the requested deeper check.** Use `--json` when parsing results. Use `--strict` only for `lint`, `audit`, or `review` when the user wants a gate. Never treat advisory findings as validation failures.
5. **Verify and report.** Capture the exit code, stdout, and stderr. Report the exact command, exit code, and finding codes. If you edited files, re-run the same command and show the new result. Do not edit the target skill unless the user asked you to fix it.

## Working example

```sh
# Build once inside the skillcheck repository.
mise run build

# Validate first; use JSON when another step will parse the result.
./skillcheck validate --json ./my-skill
./skillcheck lint --json ./my-skill
./skillcheck audit --json ./skill-a ./skill-b

# Opt-in LLM review with an OpenAI-compatible endpoint.
./skillcheck review --base-url http://localhost:11434/v1 --model qwen2.5:14b-instruct --json ./my-skill

# Behavioral eval cases from <skill>/evals/evals.json.
./skillcheck eval --base-url http://localhost:11434/v1 --model qwen2.5:14b-instruct --json ./my-skill
```

## Gotchas

- `validate` exits `0` when valid (warnings allowed), `1` for validation errors, `2` for usage errors, and `3` for I/O failures. I/O failures take precedence over validation errors.
- The required file is exactly SKILL.md; lowercase skill.md is invalid. The `name` must match the parent directory name. Unknown frontmatter fields are errors, `metadata` values must be quoted strings, `compatibility` must be 1–500 characters, and `allowed-tools` must contain at least one non-whitespace token.
- `lint`, `audit`, and `review` exit `0` with findings unless `--strict` is passed (`1`). Input/prerequisite/provider errors exit `3` and take precedence over `1`. Field-level validation errors do not block these commands.
- `audit` and `validate` do not recurse; pass every skill directory explicitly. Duplicate paths in `audit` are deduplicated by cleaned absolute path.
- `review` and `eval` accept exactly one skill directory and make no network call unless base URL and model are configured. Flags override environment variables. API keys belong in a plain text `--api-key-file` (trimmed) or `SKILLCHECK_LLM_API_KEY`, never a CLI flag.
- `review` appends /chat/completions unless the base URL already ends with it. Findings are advisory by default; `--strict` exits `1` only when findings are emitted. Caching is on by default under the XDG cache; pass `--no-cache` when a fresh provider call is required. License review is excluded.
- `eval` reads `<skill>/evals/evals.json` by default (`--evals` overrides). Input file paths are relative to the eval manifest's directory, so with the default manifest they live under `evals`. Manifest/schema errors abort before any provider call; per-case input, provider, and judge errors are recorded on that case, remaining cases continue, and the final exit is `3`. Eval never caches and never executes skill scripts.
- `--json` output is never colored and is not suppressed by `-q/--quiet`. Persistent flags (`--json`, `-q`, `--no-color`) work before or after the subcommand; local flags and paths are order-independent after the subcommand. Use `--` to terminate flag parsing.
- With `--json`, pre-case exit-3 errors print `{"results":[]}` for `review` and `eval`; exit-2 usage/config errors print nothing to stdout. Check stderr for the error message.

## Recovery

- **`validate` exits `1`:** fix the reported error codes (name, description, unknown field, metadata type, reference issues). Warnings such as long body or missing reference do not fail validation.
- **Any command exits `3`:** read stderr first. For `validate`, check path existence, directory type, and SKILL.md readability. For `review`/`eval`, check base URL, model, API key file, network, timeout, and provider schema. For `eval`, also check the manifest and input files.
- **`review` or `eval` reports schema/provider errors:** the model returned invalid JSON or failed the required schema. Use a more instruction-following model, inspect the raw error, and retry; do not silently ignore the failure.
- **`lint`/`audit`/`review` exit `1`:** findings were emitted. Fix them or report them; rerun without `--strict` if the user only wanted advisory output.
- **`eval` exits `1`:** at least one case failed. Inspect `output`, `assertions`, and `judge` in `--json` output; fix the skill or the eval expectations and rerun.

## Reference

Read [references/commands.md](references/commands.md) when you need exact flags, environment variables, exit codes, JSON schemas, or eval manifest syntax.
