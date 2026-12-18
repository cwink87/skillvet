# skillcheck command reference

Use this reference when you need exact flags, environment variables, exit codes, JSON shapes, or eval manifest syntax.

## Common CLI behavior

- Commands: `validate`, `lint`, `audit`, `review`, `eval`, and `help`. There is no catch-all subcommand and no `completion` command.
- Every positional path is a skill directory containing SKILL.md. There is no recursive discovery, no stdin input, and no direct SKILL.md file argument.
- Persistent flags: `--json`, `-q`/`--quiet`, `--no-color`, `-h`/`--help`; `--version` is root-only. Local flags and the path are order-independent after the subcommand; `--` terminates flag parsing.
- Reports go to stdout; usage errors and diagnostics go to stderr. `--json` prints one compact JSON object plus a newline, is never colored, and is not suppressed by `-q`.
- Color is enabled only when `--no-color` is absent, `NO_COLOR` is unset/empty, and `FORCE_COLOR` is set to a non-empty value other than `0` or stdout is a TTY with `TERM` not `dumb`. Help/version are never colored.
- Exit precedence: usage/config `2` > input/provider `3` > findings/failures `1` > success `0`. Help/version exit `0`; no arguments prints concise help and exits `2`.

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

## review

`skillcheck review <path>` runs an opt-in LLM rubric review on exactly one skill directory.

- Provider config: `--base-url` (env `SKILLCHECK_LLM_BASE_URL`), `--model` (env `SKILLCHECK_LLM_MODEL`), `--api-key-file` (env fallback `SKILLCHECK_LLM_API_KEY`), `--timeout` (default `60s`), `--no-cache`, `--strict`. Flags override env; API key file content is trimmed and overrides the env key; no `Authorization` header is sent without a key. Secrets are never accepted as flags.
- Endpoint: trailing slash is trimmed; /chat/completions is appended unless already present. Request is `POST` JSON `{model, temperature: 0, messages: [system, user]}` with `Content-Type: application/json` and optional `Authorization: Bearer <key>`.
- The user message is the skill review bundle: manifest of all regular files sorted by relative path plus capped content of SKILL.md, referenced Markdown, and scripts text (64 KiB/file, 256 KiB total, UTF-8 rune-boundary truncation). The bundle excludes the absolute skill path.
- Prompt version 1 rubric IDs: `description-what-when`, `body-sections`, `compatibility-necessity`, `script-quality`, `reference-focus`, `split-advice`. License review is excluded.
- Model response must be strict JSON `{"findings":[{"rubric_id","severity","confidence","evidence","suggestion"}]}`; `severity` is `warning` or `info`, `confidence` is `high`, `medium`, or `low`, and evidence/suggestion must be non-empty. Unknown rubric/enum values or missing/null findings are provider/schema errors.
- Human output: `review: ok` or `review: N finding(s)`, then `  <severity> [<rubric_id>] (<confidence>): <suggestion> (<evidence>)`.
- JSON shape: `{"results":[{"path":"...","findings":[{"rubric_id":"...","severity":"warning|info","confidence":"high|medium|low","evidence":"...","suggestion":"..."}]}]}`.
- Exit codes: `0` review ran (findings allowed), `1` `--strict` and at least one finding, `2` usage/config error (missing/extra path, unknown flag, missing base URL/model, invalid timeout), `3` prerequisite/input/provider error (missing path, unparseable skill, unreadable API key file, network/HTTP/schema failure), with `3` taking precedence over `1`.
- Caching is enabled by default under `$XDG_CACHE_HOME/skillcheck/review` or `$HOME/.cache/skillcheck/review` (disabled if neither is set), keyed by prompt version, model, normalized base URL, and bundle JSON. `--no-cache` disables reads and writes. Corrupt cache entries are treated as misses.
- With `--json`, pre-case exit-3 errors print `{"results":[]}` and an error to stderr; exit-2 config errors print nothing to stdout.

## eval

`skillcheck eval <path>` runs single-run LLM behavioral eval cases on exactly one skill directory.

- Manifest path: `<skill>/evals/evals.json` by default; `--evals <file>` overrides it (relative paths resolve against the current working directory). Input file paths are relative to the manifest's directory, so with the default manifest they live under `evals`.
- Provider flags/env match review, plus `--judge-model` (env `SKILLCHECK_LLM_JUDGE_MODEL`, defaults to the execution model). There is no `--strict` and no caching.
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
      "input_files": ["inputs/invoice.txt"]
    }
  ]
}
```

- Case fields: `id` required non-empty and unique; `prompt` required non-empty; `expected_output` optional non-empty; `assertions` optional array of `{type, value}` with `type` in `contains`, `not_contains`, `regex`, `exact` (non-empty value, Go regexp for `regex`); `input_files` optional array of non-empty relative paths. Each case needs at least one assertion or `expected_output`.
- Input files must be relative, must not escape the manifest directory lexically, and must be readable regular UTF-8 text without NUL bytes. Caps: 65,536 bytes per file and 262,144 bytes total per case, truncated on a UTF-8 rune boundary with `truncated: true` when bytes are omitted.
- Manifest parse/schema errors abort before any provider call and exit `3`. Per-case input-file, execution-provider, and judge errors are recorded on the case; remaining cases continue; final exit is `3` (precedence over case failures `1`).
- Execution system message contains instructions plus the review bundle JSON, excluding the eval manifest and all case input files so expected outputs, assertions, and inputs are not sent as skill content. User message is compact JSON `{"prompt":"...","input_files":[{"path":"...","content":"...","truncated":false}]}`. Execution is single-turn, temperature `0`, no tools, no script execution.
- Assertions run in manifest order against raw output and all must pass. The judge runs when `expected_output` is present and execution succeeded, even if assertions failed; it uses the judge model and strict JSON response `{"passed":bool,"reason":"...","evidence":"..."}` with non-empty reason and evidence. A case passes only when all assertions pass and (when run) the judge passes.
- Human output: `eval: ok` when all pass, otherwise `eval: <passed>/<total> cases passed`, followed by one line per case in manifest order: `  pass <id>`, `  fail <id>: <reason>`, or `  error <id>: <error>`. Failure reasons join `assertion <type> failed: <value>` and `judge failed: <reason>` with `; `.
- JSON shape: `{"results":[{"path":"...","cases":[{"id":"...","passed":bool,"output":"...","assertions":[{"type":"...","value":"...","passed":bool}],"judge":{"passed":bool,"reason":"...","evidence":"..."}|null,"error":"..."}]}]}`. Arrays are always arrays; `judge` is object or `null`; `error` is always a string (`""` on success).
- Exit codes: `0` all cases pass, `1` case failures and no case errors, `2` usage/config error, `3` prerequisite/input/provider/judge error (precedence over `1`). With `--json`, pre-case exit-3 errors print `{"results":[]}`; exit-2 config errors print nothing to stdout.
