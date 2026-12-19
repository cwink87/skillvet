# skillvet

`skillvet` is a Go CLI that validates Agent Skills directories against the complete
[agentskills.io specification](https://agentskills.io/specification) and follows the
[Command Line Interface Guidelines](https://clig.dev/).

Hard specification requirements are reported as **errors** and fail validation. Selected
objective recommendations are reported as **warnings** and never fail validation.
`skillvet lint` is a separate advisory heuristic layer for softer authoring guidance;
it never changes `validate` output or exit codes. `skillvet audit` adds corpus-level
checks across multiple explicit skill directories. `skillvet review` adds an opt-in
LLM-assisted rubric review using an OpenAI-compatible HTTP endpoint. `skillvet eval`
runs LLM behavioral eval cases with deterministic assertions, an optional LLM judge,
repeat trials, paired with/without-skill comparison, assertion hygiene reporting, and
optional opt-in verification scripts. `skillvet trigger` evaluates activation from
name/description metadata, and `skillvet compare` blind-judges two skill versions.

Repository: [github.com/cwink87/skillvet](https://github.com/cwink87/skillvet).

## Tooling (mise)

Go and non-module binaries are pinned in `mise.toml`:

- Go `1.27.4`
- golangci-lint `2.16.0`

```sh
mise exec -- go test ./...
mise exec -- go vet ./...
mise exec -- go build ./...
mise exec -- golangci-lint run
```

Or via mise tasks:

```sh
mise run test
mise run lint
mise run build   # writes ./skillvet
```

`mise run build` writes the executable to `./skillvet` in the repository root.
You can also build it directly:

```sh
mise exec -- go build -o skillvet ./cmd/skillvet
```

## Usage

```sh
skillvet validate ./my-skill
skillvet validate ./skill-a ./skill-b
skillvet validate --json ./my-skill
skillvet validate -q ./my-skill
skillvet lint ./my-skill
skillvet lint --strict ./my-skill
skillvet lint --json ./my-skill
skillvet audit ./skill-a ./skill-b
skillvet audit --strict ./skill-a ./skill-b
skillvet audit --json ./skill-a ./skill-b
skillvet review --base-url http://localhost:11434/v1 --model llama3 ./my-skill
skillvet review --strict --base-url https://api.example.com/v1 --model review-model ./my-skill
skillvet review --json --base-url http://localhost:11434/v1 --model llama3 ./my-skill
skillvet eval --base-url http://localhost:11434/v1 --model llama3 ./my-skill
skillvet eval --evals ./custom-evals.json --judge-model judge-model --base-url https://api.example.com/v1 --model exec-model ./my-skill
skillvet eval --json --base-url http://localhost:11434/v1 --model llama3 ./my-skill
skillvet eval --runs 3 --pass-threshold 0.67 --base-url http://localhost:11434/v1 --model llama3 ./my-skill
skillvet eval --paired --json --base-url http://localhost:11434/v1 --model llama3 ./my-skill
skillvet eval --allow-verify-scripts --base-url http://localhost:11434/v1 --model llama3 ./my-skill
skillvet review --llm-config ./llm-config.json --thinking-level high ./my-skill
skillvet trigger --base-url http://localhost:11434/v1 --model llama3 ./my-skill
skillvet compare --base-url http://localhost:11434/v1 --model llama3 ./current-skill ./baseline-skill
skillvet --help
skillvet validate --help
skillvet lint --help
skillvet audit --help
skillvet review --help
skillvet eval --help
skillvet trigger --help
skillvet compare --help
skillvet --version
```

Each positional path must be a skill directory containing a `SKILL.md` file. Paths are
processed in argument order. There is no recursive discovery, no stdin input, and no
direct `SKILL.md` file-path argument. `validate` checks spec compliance; `lint` requires
a parseable `SKILL.md` and emits advisory heuristic findings; `audit` compares multiple
explicit skill directories (duplicate paths deduped by cleaned absolute path); `review`
and `eval` require exactly one skill directory and only call the network when configured.

### Flags

| Flag | Description |
|------|-------------|
| `--json` | Print one machine-readable JSON document to stdout (disables human output and color). |
| `-q`, `--quiet` | Suppress all human-readable stdout output; exit code and stderr usage errors remain. Does not suppress `--json`. |
| `--no-color` | Disable color output. |
| `--strict` | Lint/audit/review only: exit `1` when any finding is emitted. |
| `--evals` | Eval/trigger/compare: manifest JSON path (defaults: `<path>/evals/evals.json` for eval/compare, `<path>/evals/triggers.json` for trigger). |
| `--base-url` | Review/eval/trigger/compare: OpenAI-compatible provider base URL (env `SKILLVET_LLM_BASE_URL`, then config `baseUrl`). |
| `--model` | Review/eval/trigger/compare: execution/provider model name (env `SKILLVET_LLM_MODEL`, then config `model`). |
| `--judge-model` | Eval/compare: judge model name (env `SKILLVET_LLM_JUDGE_MODEL`, then config `judgeModel`, default effective model). |
| `--api-key-file` | Review/eval/trigger/compare: file containing the provider API key (env fallback `SKILLVET_LLM_API_KEY`; secrets are not accepted as flags or config). |
| `--llm-config` | Review/eval/trigger/compare: path to an LLM configuration JSON file (env fallback `SKILLVET_LLM_CONFIG`; no automatic discovery). |
| `--thinking-level` | Review/eval/trigger/compare: select a thinking overlay (`off`, `minimal`, `low`, `medium`, `high`, `xhigh`, `max`; flag > `SKILLVET_LLM_THINKING_LEVEL` > config `thinkingLevel` > unset). |
| `--timeout` | Review/eval/trigger/compare: provider request timeout (flag > `SKILLVET_LLM_TIMEOUT` > config `timeout` > `60s`; must be positive). |
| `--runs` | Eval/trigger: number of runs per case (default `1`, must be >= 1). |
| `--pass-threshold` | Eval/trigger: case pass-rate threshold (eval default `1.0`; trigger default `0.5`; `0 < T <= 1`). |
| `--paired` | Eval only: run each case with the skill and without the skill bundle. |
| `--allow-verify-scripts` | Eval only: allow executing case `verify` argv commands (default false). |
| `--no-cache` | Review only: disable the review response cache. |
| `-h`, `--help` | Show help. Works on the root command and subcommands, and ignores other arguments. |
| `--version` | Print `skillvet 0.1.0` and exit `0` (root flag). |

Persistent flags (`--json`, `-q/--quiet`, `--no-color`) are order-independent relative
to the subcommand and positional arguments. `--strict` and positional arguments are
order-independent after the `lint`, `audit`, or `review` subcommand. Review local flags
(`--strict`, `--base-url`, `--model`, `--api-key-file`, `--llm-config`, `--thinking-level`,
`--timeout`, `--no-cache`) and the path are order-independent after `review`. Eval local
flags (`--evals`, `--base-url`, `--model`, `--judge-model`, `--api-key-file`,
`--llm-config`, `--thinking-level`, `--timeout`, `--runs`, `--pass-threshold`, `--paired`,
`--allow-verify-scripts`) and the path are order-independent after `eval`. Trigger local
flags and the path are order-independent after `trigger`; compare local flags and both
paths are order-independent after `compare`. `--` terminates flag parsing.

Color is enabled only when all of the following hold: `--no-color` is absent,
`NO_COLOR` is unset/empty, `FORCE_COLOR` is unset/empty/`0` **or** stdout is a TTY
with `TERM != dumb`. JSON output is never colored. Help/version output is never colored.

## Exit codes

### `validate`

| Code | Meaning |
|------|---------|
| `0` | All supplied paths are valid (warnings allowed). |
| `1` | One or more **validation failures** (invalid skill content), and no I/O failures. |
| `2` | Usage error (unknown command, unknown flag, missing required path argument) or unexpected internal CLI error. |
| `3` | One or more **I/O failures** (path missing, path not a directory, `SKILL.md` unreadable), even if validation failures also occurred. |

### `lint`

| Code | Meaning |
|------|---------|
| `0` | Lint ran successfully; findings are allowed without `--strict`. |
| `1` | `--strict` was passed and at least one finding was emitted. |
| `2` | Usage error (unknown command/flag, missing path argument). |
| `3` | One or more prerequisite/I/O failures (path missing, not a directory, `SKILL.md` missing or unparseable), taking precedence over `--strict` exit `1`. |

### `audit`

| Code | Meaning |
|------|---------|
| `0` | Audit ran successfully; findings are allowed without `--strict`. |
| `1` | `--strict` was passed and at least one finding was emitted. |
| `2` | Usage error (unknown command/flag, missing path argument). |
| `3` | One or more prerequisite/I/O failures, taking precedence over `--strict` exit `1`. |

### `review`

| Code | Meaning |
|------|---------|
| `0` | Review ran successfully; findings are allowed without `--strict`. |
| `1` | `--strict` was passed and at least one finding was emitted. |
| `2` | Usage/configuration error (missing/extra paths, unknown flag, missing base URL/model, invalid timeout). |
| `3` | Prerequisite/input/provider error (missing path, unparseable skill, unreadable API key file, network/HTTP/schema failure), taking precedence over `--strict` exit `1`. |

### `eval`

| Code | Meaning |
|------|---------|
| `0` | Eval ran and every case passed. |
| `1` | Eval ran with no case errors and at least one case failed its threshold or (with `--paired`) regressed. |
| `2` | Usage/configuration error (missing/extra paths, unknown flag, missing base URL/model, invalid timeout, invalid `--runs` or `--pass-threshold`). |
| `3` | Prerequisite/input/provider/judge error (missing skill or manifest, invalid manifest, unreadable API key file, or any case error), taking precedence over exit `1`. |

### `trigger`

| Code | Meaning |
|------|---------|
| `0` | Trigger evaluation ran and every case passed. |
| `1` | At least one case failed its trigger-rate threshold and no case errors occurred. |
| `2` | Usage/configuration error (missing/extra paths, unknown flag, missing base URL/model, invalid timeout, invalid `--runs`/`--pass-threshold`). |
| `3` | Prerequisite/input/provider/schema error (missing skill/manifest, invalid manifest, unreadable API key file, or any run error), taking precedence over exit `1`. |

### `compare`

| Code | Meaning |
|------|---------|
| `0` | Comparison ran with no case errors (regardless of wins/ties). |
| `2` | Usage/configuration error (missing/extra paths, unknown flag, missing base URL/model, invalid timeout). |
| `3` | Prerequisite/input/provider/judge error (missing skill/manifest, invalid manifest, unreadable API key file, execution/judge error). |

Help and version requests exit `0`. `skillvet` with no arguments prints concise help
to stdout and exits `2`.

## Output

Validation reports go to **stdout**. Usage errors and diagnostics go to **stderr**;
on a usage error stdout is empty.

### Human output

```text
my-skill: valid
  warning: SKILL.md body has 500 lines; keep it under 500 lines
bad-skill: invalid
  error: directory name "bad-skill" must match skill name "other-name"
  warning: file reference "references/missing.md" in SKILL.md does not exist relative to the skill root
```

- Per path: `<path>: valid` or `<path>: invalid`.
- Errors first (`  error: <message>`), then warnings (`  warning: <message>`).
- Deterministic order, no timestamps, `path` echoed exactly as supplied.
- `-q`/`--quiet` suppresses all of this output.

### JSON output (`--json`)

Exactly one JSON object followed by a newline:

```json
{
  "valid": false,
  "results": [
    {
      "path": "my-skill",
      "valid": false,
      "errors": [
        {"code": "name-invalid-characters", "message": "name \"My-Skill\" may only contain lowercase letters (a-z), digits (0-9), and hyphens (-)"}
      ],
      "warnings": [
        {"code": "reference-missing", "message": "file reference \"references/missing.md\" in SKILL.md does not exist relative to the skill root"}
      ]
    }
  ]
}
```

- Top-level `valid` is true only if every result is valid.
- `errors` and `warnings` are always arrays (`[]` when empty, never `null`).
- Results preserve argument order.
- Every finding has a stable kebab-case `code` and a human-readable `message`.

## Validation rules

### Path and directory structure

| Code | Severity | Rule |
|------|----------|------|
| `path-not-found` | error (I/O) | Path does not exist. |
| `path-not-directory` | error (I/O) | Path exists but is not a directory. |
| `skill-md-missing` | error | Directory has no case-sensitive `SKILL.md`. If only `skill.md` exists, the message suggests renaming it. |
| `skill-md-unreadable` | error (I/O) | `SKILL.md` cannot be read. |

Optional files/directories (`scripts/`, `references/`, `assets/`, anything else) are
allowed. The parent directory name is the base name of the cleaned absolute path
(symlinks are not resolved).

### `SKILL.md` framing

`LF` and `CRLF` line endings are accepted (`CRLF` normalized to `LF`). The file must
begin with a line containing exactly `---`, followed later by a closing line containing
exactly `---`. The YAML between them must be a valid mapping with no duplicate keys.
The Markdown body after the closing delimiter may be empty and has no format
restrictions. Framing/parsing failures stop field and warning checks.

| Code | Severity | Rule |
|------|----------|------|
| `frontmatter-missing` | error | File does not start with a `---` line. |
| `frontmatter-unclosed` | error | No closing `---` line. |
| `frontmatter-invalid-yaml` | error | Invalid YAML or duplicate mapping key. |
| `frontmatter-not-mapping` | error | Frontmatter is empty/null, a sequence, or a scalar instead of a mapping. |
| `frontmatter-unknown-field` | error | Field outside the allowed set (one error per field, sorted). |

Allowed fields are exactly: `name`, `description`, `license`, `compatibility`,
`metadata`, `allowed-tools`.

### Field rules

| Code | Severity | Rule |
|------|----------|------|
| `name-missing` | error | Required field absent. |
| `name-type` | error | `name` is not a string. |
| `name-empty` | error | `name` is empty. |
| `name-too-long` | error | `name` exceeds 64 characters. |
| `name-invalid-characters` | error | `name` contains anything outside `a-z`, `0-9`, `-` (uppercase, Unicode, underscore, spaces, etc.). |
| `name-leading-hyphen` | error | `name` starts with `-`. |
| `name-trailing-hyphen` | error | `name` ends with `-`. |
| `name-consecutive-hyphens` | error | `name` contains `--`. |
| `name-directory-mismatch` | error | `name` does not exactly match the parent directory name. |
| `description-missing` | error | Required field absent. |
| `description-type` | error | `description` is not a string. |
| `description-empty` | error | `description` is empty or whitespace-only. |
| `description-too-long` | error | `description` exceeds 1024 characters. |
| `license-type` | error | `license` is present but not a string. |
| `compatibility-type` | error | `compatibility` is present but not a string. |
| `compatibility-empty` | error | `compatibility` is present but zero-length. |
| `compatibility-too-long` | error | `compatibility` exceeds 500 characters. |
| `metadata-type` | error | `metadata` is present but not a mapping. |
| `metadata-non-string-key` | error | A `metadata` key is not a string. |
| `metadata-non-string-value` | error | A `metadata` value is not a YAML string (numbers, booleans, null, sequences, mappings). Quote values such as `version: "1.0"`. |
| `allowed-tools-type` | error | `allowed-tools` is present but not a string. |
| `allowed-tools-format` | error | `allowed-tools` is present but empty or whitespace-only (must contain at least one non-whitespace tool token). |

Notes:

- `name` is 1–64 characters, ASCII lowercase letters/digits/hyphens only, no leading or
  trailing hyphen, no consecutive hyphens, exact parent-directory match.
- `description` is 1–1024 characters and must contain at least one non-whitespace
  character.
- `license` may be any string, including empty.
- `compatibility`, if present, must be 1–500 characters (whitespace-only of length ≥1 is
  allowed).
- `metadata` is a mapping from string keys to string values; an empty mapping is valid.
- `allowed-tools` must contain at least one non-whitespace token; any whitespace separates tokens and leading/trailing/multiple whitespace is allowed. Its tool syntax and tool names are not parsed.
- All applicable field errors are reported independently; multiple violations in one
  field produce multiple errors.

### Recommendations (warnings)

Warnings never make a skill invalid and never affect the exit code.

| Code | Rule |
|------|------|
| `skill-md-too-many-lines` | Markdown body line count (frontmatter excluded) is ≥500 (recommended: keep under 500). A trailing newline does not add an empty line. |
| `body-too-many-tokens` | Estimated body tokens `floor(rune_count(body) / 4)` is ≥5000 (recommended: under 5000). |
| `reference-absolute` | A file reference is absolute (`/...`, `C:...`, `file:...`). |
| `reference-escapes-root` | A cleaned relative file reference is `..` or starts with `../`. |
| `reference-too-deep` | A file reference has more than one directory level (e.g. `references/sub/file.md`). |
| `reference-missing` | A relative file reference within the skill root does not exist. |
| `reference-chain-too-deep` | A referenced file contains a local file reference (second hop or deeper from `SKILL.md`). |
| `reference-cycle` | A reference targets a file already in the current ancestor chain (including `SKILL.md`). |
| `reference-file-too-many-lines` | A traversed referenced Markdown file has ≥500 lines. |
| `reference-file-too-many-tokens` | A traversed referenced Markdown file is estimated at ≥5000 tokens (`floor(rune_count(file content) / 4)`). |

File references are extracted in document order from the Markdown body using a
CommonMark parser:

- inline links/images `[text](dest)` / `![alt](dest)`;
- reference-style links/images (`[text][id]`, `[text][]`, shortcut `[text]`) resolved through definitions;
- autolinks (`<https://...>`, `<mailto:...>`);
- inline/block raw HTML `<a href="...">` and `<img src="...">`;
- inline code spans whose trimmed content is a path-like token;
- fenced/indented code-block lines whose trimmed content is exactly one path-like token.

A **path-like token** is a single non-empty token with no whitespace, does not start
with `-`, contains only `[A-Za-z0-9._/-]`, and either contains `/` or ends with a file
extension matching `\.[A-Za-z][A-Za-z0-9]{0,7}`. Code-block lines with multiple tokens
(such as shell commands) or Markdown link syntax are ignored.

Empty destinations, `#anchors`, and URI schemes (`://`, `mailto:`) are ignored. Fragments
(`#...`) are stripped from local destinations; no percent-decoding is performed.
Identical `(code, source, target)` warnings are emitted once in depth-first document
order. Bare prose paths are not interpreted. Existence checks are never performed for
absolute or escaping targets.

Nested references: existing local `.md`/`.markdown` files inside the skill root are
traversed depth-first. A reference from a referenced file warns
`reference-chain-too-deep` (unless it is a cycle, which warns `reference-cycle` and
stops). Non-Markdown targets are not parsed or traversed. Each referenced Markdown file
is parsed once for size warnings; unreadable referenced files are skipped.

## Lint output

Lint findings are advisory and separate from validation. Lint requires a parseable
`SKILL.md` (same frontmatter framing/YAML parser as `validate`); field-level validation
errors do not block linting. Missing/unparseable paths print an error to stderr, are
omitted from results, and cause exit `3`.

### Lint human output

```text
my-skill: ok
bad-skill: 2 findings
  warning [description-too-short] (medium): description is 6 characters; aim for at least 40 characters describing what the skill does and when to use it (description: "Helps.")
  warning [body-empty] (high): SKILL.md body is empty; add instructions for the agent (body is empty)
```

- Per path: `<path>: ok`, `<path>: 1 finding`, or `<path>: N findings`.
- Each finding: `  warning [<code>] (<confidence>): <message> (<evidence>)`.
- `-q`/`--quiet` suppresses human stdout; exit codes and stderr errors remain.

### Lint JSON output (`--json`)

Exactly one JSON object followed by a newline:

```json
{
  "results": [
    {
      "path": "my-skill",
      "findings": [
        {"code": "description-too-short", "message": "...", "confidence": "medium", "evidence": "description: \"Helps.\""}
      ]
    }
  ]
}
```

`findings` is always an array (`[]` when empty). Results preserve argument order;
prerequisite-failed paths are omitted. JSON is never colored and is unaffected by `-q`.
Color applies only to human labels (`ok`, `warning`) under the same rules as `validate`.

### Lint heuristics

All lint findings have `confidence` (`high`, `medium`, `low`) and non-empty `evidence`.
Findings are ordered: description, body (L4 rule order), scripts (sorted path), reference
focus (DFS document order, then skill-level load guidance); duplicate `(code, evidence)`
findings are emitted once.

#### Description quality

Applied only when `description` is a present non-whitespace string. Evidence is
`description: "<value>"`, truncated to the first 80 code points plus `...`.

| Code | Confidence | Rule |
|------|------------|------|
| `description-too-short` | medium | Trimmed description is under 40 characters. |
| `description-missing-when` | medium | Description lacks any of `when`, `whenever`, `use this skill`, `use for`, `use to`, `trigger`. |
| `description-not-imperative` | low | Description starts with `this skill`, `a skill`, `the skill`, `it `, `helps`, `provides`, `allows`, or `enables`. |

#### Body structure

| Code | Confidence | Rule |
|------|------------|------|
| `body-empty` | high | Body is empty/whitespace-only; other body heuristics are skipped. |
| `body-missing-headings` | low | Non-empty body has no Markdown heading. |
| `body-missing-steps` | medium | No ordered list and no heading containing `step`, `workflow`, `procedure`, `instructions`, or `how to`. |
| `body-missing-examples` | medium | No fenced/indented code block and no `example`, `e.g.`, `sample`, or `demo`. |
| `body-missing-edge-cases` | low | No `edge case`, `error`, `troubleshoot`, `common issue`, `gotcha`, `limitation`, `failure`, or `fallback`. |
| `body-missing-grounding` | low | No word token starting with `read`, `file`, `path`, `input`, `schema`, `definition`, `inspect`, `parse`, `source`, `repositor`, `repo`, `director`, `load`, `open`, `config`, `document`, or `data`. |
| `body-missing-verification` | low | No word token starting with `verif`, `validat`, `check`, `test`, `confirm`, `assert`, or `lint`. |
| `body-missing-recovery` | low | No word token starting with `error`, `fail`, `fallback`, `recover`, `retry`, `troubleshoot`, or `exception`. |

#### Script hygiene

Scope: regular files under `scripts/` recursively, sorted by relative path. Missing
`scripts/` produces no findings. Known script extensions: `.sh`, `.bash`, `.zsh`, `.py`,
`.js`, `.mjs`, `.ts`, `.rb`, `.pl`, `.ps1`. Shell scripts are `.sh`/`.bash`/`.zsh` or
files whose shebang contains `sh`/`bash`/`zsh`. On Windows, executable-bit checks are
skipped. Unreadable files skip content rules.

| Code | Confidence | Rule |
|------|------------|------|
| `script-not-executable` | high | Regular file under `scripts/` has no execute bit. |
| `script-missing-shebang` | high | Known script extension (except `.ps1`) without a first-line `#!`. |
| `script-shell-missing-error-handling` | low | Shell script lacks `set -e` and `set -o errexit`. |
| `script-missing-usage` | low | Known script extension lacks `usage` and `--help`. |

#### Reference focus

Traverses existing local `.md`/`.markdown` files inside the skill root reachable from
`SKILL.md` using the same extraction/traversal rules as `validate`; each file is parsed
once, cycles stop, non-Markdown targets are skipped. Size/chain warnings remain in
`validate`.

| Code | Confidence | Rule |
|------|------------|------|
| `reference-file-no-headings` | low | Non-empty referenced Markdown file has no Markdown heading. |
| `reference-file-many-sections` | low | Referenced Markdown file has more than 8 level-1/2 headings. |
| `reference-missing-load-guidance` | low | At least one referenced Markdown file is traversed and `SKILL.md` has no word token starting with `read`, `load`, `consult`, `when`, `whenever`, `before`, `after`, `if`, `need`, or `detail`. |

## Audit output

Audit compares multiple explicit skill directories; it performs no recursive discovery.
Paths are deduped by cleaned absolute path (first supplied path is the display label),
and skills are analyzed in ascending cleaned-absolute-path order. A skill must have a
parseable `SKILL.md`; field-level validation errors do not block auditing.
Missing/unparseable paths print an error to stderr, are omitted, and cause exit `3`.

### Audit human output

```text
audit: ok
```

```text
audit: 1 finding
  warning [duplicate-name] (high): skill name "pdf-tools" is declared by 2 skills (name: "pdf-tools"; skills: /path/a, /path/b)
```

- Header: `audit: ok`, `audit: 1 finding`, or `audit: N findings`.
- Each finding: `  warning [<code>] (<confidence>): <message> (<evidence>; skills: <paths>)`.
- `-q`/`--quiet` suppresses human stdout; exit codes and stderr errors remain.

### Audit JSON output (`--json`)

Exactly one JSON object followed by a newline:

```json
{
  "findings": [
    {
      "code": "duplicate-name",
      "message": "skill name \"pdf-tools\" is declared by 2 skills",
      "confidence": "high",
      "evidence": "name: \"pdf-tools\"",
      "skills": ["/path/a", "/path/b"]
    }
  ]
}
```

`findings` and each `skills` array are always arrays (`[]` when empty). Findings are
ordered by group: `duplicate-name`, `metadata-key-conflict`, `description-duplicate`,
`description-similar`, `duplicate-trigger-phrase`; duplicates by `(code, evidence, skills)`
emit once. JSON is never colored and is unaffected by `-q`. Color applies only to human
labels (`ok`, `warning`) under the same rules as `validate`.

### Audit checks

| Code | Confidence | Rule |
|------|------------|------|
| `duplicate-name` | high | Two or more skills declare the same non-empty `name`. Evidence `name: "..."`; skills list all declaring skills sorted by path. |
| `metadata-key-conflict` | low | A `metadata` key has more than one distinct string value across skills (non-string entries skipped). Evidence lists distinct values sorted; skills list all declaring skills. |
| `description-duplicate` | high | Two descriptions have identical non-empty token sets after lowercasing, punctuation splitting, and stopword removal. |
| `description-similar` | medium | Two non-duplicate descriptions each have at least 3 tokens and token-set Jaccard similarity `>= 0.6`. |
| `duplicate-trigger-phrase` | medium | Two or more skills share the same normalized trigger phrase (>=2 tokens) extracted after `when`, `whenever`, `use when`, `use this skill when`, `use for`, `use this skill for`, or `use to`, stopping at `.`, `!`, `?`, `;`, or newline. |

Description stopwords: `a, an, and, are, as, at, be, by, can, do, does, for, from, in,
into, is, it, of, on, or, should, skill, skills, that, the, this, to, use, used, user,
users, using, when, whenever, will, with, you, your`.

## LLM configuration

`review`, `eval`, `trigger`, and `compare` share provider-neutral LLM configuration.
`--llm-config <file>` loads an explicit UTF-8 JSON object; otherwise
`SKILLVET_LLM_CONFIG` supplies the path. There is no automatic config discovery.

```json
{
  "baseUrl": "https://openrouter.ai/api/v1",
  "model": "openrouter/auto",
  "judgeModel": "openrouter/auto",
  "timeout": "60s",
  "thinkingLevel": "high",
  "headers": {
    "HTTP-Referer": "https://example.com",
    "X-Title": "$APP_TITLE"
  },
  "request": {
    "provider": {"allow_fallbacks": true, "data_collection": "deny", "zdr": true},
    "plugins": [{"id": "auto-router"}]
  },
  "thinkingLevels": {
    "high": {"provider": {"sort": "quality"}},
    "low": {"provider": {"sort": "price"}}
  },
  "models": {
    "openrouter/auto": {
      "headers": {"X-Route": "model-value"},
      "request": {"provider": {"sort": "price"}},
      "thinkingLevels": {
        "high": {"provider": {"sort": "throughput"}}
      }
    }
  }
}
```

- Allowed structural fields are `baseUrl`, `model`, `judgeModel`, `timeout`,
  `headers`, `request`, `thinkingLevel`, `thinkingLevels`, and `models`. Unknown fields,
  duplicate keys, wrong types, structural nulls, empty required strings, non-positive
  durations, API-key fields, reserved request fields (`model`, `messages`, `temperature`,
  `stream`), and sensitive headers (`Content-Type`, `Authorization`) are rejected before
  any provider call.
- `request` contains arbitrary JSON request extensions. Header maps are string maps.
  Model overrides apply by exact model name; execution and judge requests select their
  own effective overrides, and compare applies execution settings symmetrically to both
  sides.
- Precedence for connection settings is explicit CLI flag > corresponding environment
  variable (`SKILLVET_LLM_BASE_URL`, `SKILLVET_LLM_MODEL`, `SKILLVET_LLM_JUDGE_MODEL`,
  `SKILLVET_LLM_TIMEOUT`, `SKILLVET_LLM_THINKING_LEVEL`) > config file > defaults.
  `--api-key-file` overrides `SKILLVET_LLM_API_KEY`; keys are never read from config.
  Invalid explicit values do not silently fall back.
- Thinking levels are `off`, `minimal`, `low`, `medium`, `high`, `xhigh`, and `max`.
  `--thinking-level`, `SKILLVET_LLM_THINKING_LEVEL`, and config `thinkingLevel` select a
  level (flag > env > config; unset applies no overlay); config `thinkingLevels` maps
  (global and per-model) contain request extensions for that level. Effective requests
  merge base global -> base model -> global selected-level -> model selected-level and
  apply to execution and judge calls. No Pi import/runtime or implicit thinking default
  is used.
- Header interpolation supports `$NAME`, `${NAME}`, and `$$` (literal dollar) using the
  process environment. Missing/empty variables and malformed references are config
  errors. Expansion is nonrecursive; body values are literal; `!command` values are
  literal and never executed. Model headers override global headers case-insensitively.
- Effective headers and request extensions merge: objects recursively, arrays and
  scalars replaced, `null` treated as an ordinary value. Validation happens before any
  provider request.
- Invalid config exits `2` with a diagnostic to stderr and empty stdout. Missing or
  unreadable config files exit `3` with the command's normal pre-case JSON shape when
  `--json` is used. Diagnostics never include header values, API keys, or request bodies.
- Provider HTTP errors report only the operation and status code; untrusted provider
  response bodies are omitted from all LLM command errors.

## Review output

`skillvet review <path>` accepts exactly one skill directory. It is opt-in: no network
call is made unless base URL and model are configured. `validate`, `lint`, and `audit`
never call the network.

### Provider configuration

- Base URL/model: `--base-url`/`--model` flags override `SKILLVET_LLM_BASE_URL`/
  `SKILLVET_LLM_MODEL`, which override config `baseUrl`/`model`.
- API key: `--api-key-file` (trimmed file content) overrides `SKILLVET_LLM_API_KEY`;
  if neither is set, no `Authorization` header is sent. Secrets are never flags or config.
- `--llm-config` / `SKILLVET_LLM_CONFIG` loads shared headers, request extensions, and
  thinking overlays; `--thinking-level` / `SKILLVET_LLM_THINKING_LEVEL` selects one.
  See [LLM configuration](#llm-configuration).
- Endpoint: trailing `/` is trimmed; `/chat/completions` is appended unless the base
  URL already ends with it.
- Request: `POST` JSON `{model, temperature: 0, messages: [system, user]}` with
  `Content-Type: application/json`, optional custom headers/request extensions, and
  optional `Authorization: Bearer <key>`.
- Timeout: `--timeout` > `SKILLVET_LLM_TIMEOUT` > config `timeout` > `60s`; must be positive.

### Review bundle

A manifest lists all regular files under the skill root (sorted by relative slash path)
with `path`, `size`, `kind` (`skill-md`, `script`, `markdown`, `other`), `included`, and
`truncated`. Content is included in order:

1. `SKILL.md`;
2. referenced Markdown files reachable from `SKILL.md` (depth-first document order,
   each once, cycles stop, non-Markdown skipped);
3. text files under `scripts/` recursively, sorted by relative path.

Text means valid UTF-8 with no NUL byte; non-text scripts remain in the manifest but
are omitted from content. Caps: 65,536 bytes per file and 262,144 bytes total,
truncated on a UTF-8 rune boundary. The user message is compact JSON
`{"manifest":[...],"files":[{"path","content"}]}` and excludes the absolute skill path.

### Rubrics

Prompt version `2` defines these rubric IDs:

| Rubric ID | Focus |
|-----------|-------|
| `description-what-when` | Description explains what the skill does, when to use it, and includes relevant keywords. |
| `body-sections` | Body has step-by-step instructions, examples of inputs/outputs, and common edge cases. |
| `compatibility-necessity` | Present `compatibility` is justified by specific environment requirements (no finding if absent). |
| `script-quality` | Scripts are self-contained or document dependencies, include helpful errors, and handle edge cases (no finding if no scripts). |
| `reference-focus` | Referenced files are focused and reasonably sized (no finding if no references). |
| `split-advice` | Long `SKILL.md` content should move into referenced files (no finding when short). |
| `grounding-verification` | Body explains how to identify or read inputs, files, schemas, or definitions and how to verify outputs before finishing. |
| `scope-coherence` | Skill covers one coherent unit of work that is neither too narrow nor too broad. |
| `trigger-precision` | Description states what the skill does and when to use it, is pushy about applicable contexts, and excludes near-miss contexts. |
| `recovery-gotchas` | Skill includes failure/recovery guidance, edge cases, and environment-specific gotchas. |
| `reference-load-guidance` | Referenced files are focused and `SKILL.md` says when or why to load each one. |

License review is excluded.

The model must return only JSON:
`{"findings":[{"rubric_id","severity","confidence","evidence","suggestion"}]}`.
`severity` is `warning` or `info`; `confidence` is `high`, `medium`, or `low`;
`evidence` and `suggestion` must be non-empty; unknown rubric/enum values or a missing/null
`findings` array are errors. Findings are deduplicated and sorted by rubric order, then
evidence, suggestion, severity, confidence.

### Review caching

Caching is enabled by default. Cache directory is
`$XDG_CACHE_HOME/skillvet/review` or `$HOME/.cache/skillvet/review` (disabled if
neither env var is set). Key is SHA-256 of the cache-key version, prompt version,
model, normalized base URL, bundle JSON, canonical effective custom headers
(case-insensitive names), and canonical effective request extensions. API keys are
excluded; unused model overrides do not affect a request's key. All pre-customization
cache keys are ignored (old cache files remain on disk). Cache files are `<key>.json`
with mode `0600`. Cache hits skip HTTP; corrupt/invalid entries are treated as misses;
cache read/write errors are ignored. `--no-cache` disables reads and writes.

### Review human output

```text
review: ok
```

```text
review: 1 finding
  warning [description-what-when] (medium): Describe what the skill does and when to use it. (description: Helps with PDFs.)
```

- Header: `review: ok`, `review: 1 finding`, or `review: N findings`.
- Each finding: `  <severity> [<rubric_id>] (<confidence>): <suggestion> (<evidence>)`.
- `-q`/`--quiet` suppresses human stdout; exit codes and stderr errors remain.

### Review JSON output (`--json`)

Exactly one JSON object followed by a newline:

```json
{
  "results": [
    {
      "path": "my-skill",
      "findings": [
        {
          "rubric_id": "description-what-when",
          "severity": "warning",
          "confidence": "medium",
          "evidence": "description: Helps with PDFs.",
          "suggestion": "Describe what the skill does and when to use it."
        }
      ]
    }
  ]
}
```

`results` and `findings` are always arrays (`[]` when empty). Failed reviews print
`{"results":[]}` with `--json`, an error to stderr, and exit `3`. JSON is never colored
and is unaffected by `-q`.

## Eval output

`skillvet eval <path>` accepts exactly one skill directory. It is opt-in: no network
call is made unless base URL and model are configured. `validate`, `lint`, and `audit`
never call the network; `eval` never writes a cache.

### Eval manifest

By default, cases are read from `<skill>/evals/evals.json`; `--evals <file>` overrides
the path (relative paths resolve against the current working directory). The manifest
must be a valid UTF-8 JSON object:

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

- `cases` is required and non-empty; unknown top-level, case, and assertion fields are errors.
- `id` is required, non-empty, and unique; `prompt` is required and non-empty.
- `expected_output` is optional; when present it must be non-empty and triggers the LLM judge.
- `assertions` is optional; each item has `type` in `contains`, `not_contains`, `regex`,
  or `exact` and a non-empty `value`. `regex` values must compile as Go regexps.
- `input_files` is optional; each path is relative to the manifest directory, must not be
  absolute or escape that directory, and must be readable regular UTF-8 text without NUL
  bytes. Per-file cap is 65,536 bytes and total cap per case is 262,144 bytes, truncated
  on a UTF-8 rune boundary (`truncated: true` when bytes are omitted).
- Each case needs at least one assertion or `expected_output`; cases execute sequentially
  in manifest order. Manifest parse/schema errors abort before any provider call (exit `3`).

### Eval execution and judge

- Provider configuration matches review (`--base-url`, `--model`, `--api-key-file`,
  `--llm-config`, `--timeout`; env/config fallbacks). `--judge-model` /
  `SKILLVET_LLM_JUDGE_MODEL` / config `judgeModel` overrides the judge model and defaults
  to the execution model. Execution and judge requests each apply the exact-model
  customization for their own model.
- The execution system message contains instructions to complete the task using the skill
  bundle followed by the review bundle JSON. The eval manifest and all case input files
  are excluded from that bundle so expected outputs, assertions, and inputs are not sent
  as skill content. The user message is compact JSON
  `{"prompt":"...","input_files":[{"path":"...","content":"...","truncated":false}]}`.
- Execution is a single `POST` to `/chat/completions` with `temperature: 0`, two messages,
  and optional bearer auth. No tools are used and no skill scripts are executed.
- Deterministic assertions run against the raw output in manifest order and all must pass:
  `contains`, `not_contains`, `regex`, and `exact`.
- When `expected_output` is present and execution succeeded, the judge runs even if
  assertions failed. Judge request uses the judge model and compact JSON
  `{"prompt","expected_output","actual_output"}`; the judge must return strict JSON
  `{"passed":true|false,"reason":"...","evidence":"..."}` with non-empty reason and
  evidence. Unknown fields are ignored; invalid JSON/schema is a case error.
- A case passes only when all assertions pass and (when run) the judge passes. Provider,
  input-file, and judge errors are recorded on the case; remaining cases continue and
  exit `3` takes precedence over case failures (`1`). There is no cache.
- Repeat trials: `--runs N` executes each case N times sequentially. Per-run results
  include `passed`, `output`, `assertions`, `judge`, `error`, `duration_ms`, and `usage`.
  A case's `pass_rate` is passed runs divided by N and passes when no error occurred and
  `pass_rate >= --pass-threshold` (default `1.0`, so every run must pass). Case aggregate
  `output`/`assertions`/`judge` come from the last run; `error` is the first run error;
  `duration_ms`/`usage` are summed across runs.
- Paired mode: `--paired` runs each case with the skill bundle and without it per run.
  Without-skill runs use the same user message/input/assertions/judge with system prompt
  `You are an AI agent completing a task. Answer the user's request. Return only the final answer.`
  and no bundle. Paired results include `without_skill`, `delta` (with pass rate minus
  without pass rate), `gain` (with passes, without fails), and `regression` (without
  passes, with fails). A paired case passes when the with-skill side passes and does not
  regress; any side/run error exits `3`.
- Extended output (`--runs > 1` or `--paired`) adds per-case `pass_rate`, `runs`, and
  (when paired) `paired`; top-level `summary` and `assertion_hygiene`. Assertion hygiene
  reports each assertion's `passed`/`failed`/`errors` counts across all runs and paired
  sides with status `always_pass`, `always_fail`, `mixed`, or `unverifiable`.
- Optional verification scripts: a case may declare `verify` as a non-empty argv string
  array. It is never executed unless `--allow-verify-scripts` is passed; otherwise eval
  exits `2` before any provider call. When allowed, each run executes the argv without a
  shell in the skill root, with raw model output on stdin, `SKILLVET_CASE_ID` in the
  environment, and `--timeout` per command. Exit 0 passes; nonzero exit fails the run
  (`verify failed: exit code <N>`); start failure/timeout is a run error (exit `3`).
  Results include a `verify` object when verification ran:
  `{command, passed, exit_code, stdout, stderr, error}` (stdout/stderr capped at 65,536
  bytes). A run passes only when assertions, verification (when configured), and judge
  (when configured) all pass. `compare` ignores `verify` fields.

### Eval human output

```text
eval: ok
  pass extract-invoice
```

```text
eval: 1/3 cases passed
  pass extract-invoice
  fail edge-case: assertion contains failed: 42.00
  error broken: eval provider returned HTTP 500
```

- All pass: header `eval: ok`.
- Otherwise: header `eval: <passed>/<total> cases passed`.
- Per case in manifest order: `  pass <id>`, `  fail <id>: <reason>`, or `  error <id>: <error>`.
- Failure reasons join failed assertion descriptions `assertion <type> failed: <value>`
  and `judge failed: <reason>` with `; `.
- `-q`/`--quiet` suppresses human stdout; color applies only to human labels (`ok`, `pass`
  green; `fail`, `error` red) under the same rules as other commands.
- Default single-run human output is unchanged. Extended human output (`--runs > 1` or
  `--paired`) adds run markers and, when the manifest has assertions, one hygiene line:
  ```text
  eval: 0/1 cases passed
    fail paired (with 0/1, without 1/1, regression): assertion contains failed: ok
  assertion hygiene: 0 always_pass, 0 always_fail, 1 mixed, 0 unverifiable
  ```
  Non-paired extended lines use `(passed/total runs)`; paired lines use
  `(with w/N, without wo/N[, regression])`.

### Eval JSON output (`--json`)

Exactly one JSON object followed by a newline:

```json
{
  "results": [
    {
      "path": "my-skill",
      "cases": [
        {
          "id": "extract-invoice",
          "passed": true,
          "output": "The total is 42.00",
          "assertions": [
            {"type": "contains", "value": "42.00", "passed": true}
          ],
          "judge": {
            "passed": true,
            "reason": "matches expected total",
            "evidence": "output contains 42.00"
          },
          "error": "",
          "duration_ms": 123,
          "usage": {
            "prompt_tokens": 100,
            "completion_tokens": 20,
            "total_tokens": 120
          }
        }
      ]
    }
  ]
}
```

`results`, `cases`, and `assertions` are always arrays (`[]` when empty); `judge` is an
object or `null`; `error` is always a string (`""` on success). `duration_ms` is the
non-negative wall-clock milliseconds for processing that case, and `usage` aggregates
`prompt_tokens`, `completion_tokens`, and `total_tokens` across the case's execution and
judge calls (zeros when the provider omits usage). Pre-case exit-3 errors print
`{"results":[]}` with `--json`; exit-2 usage/config errors print nothing to stdout. JSON
is never colored and is unaffected by `-q`.

Default single-run JSON keeps exactly this case shape. Extended modes (`--runs > 1` or
`--paired`) add:

- per case: `pass_rate`, `runs` (each with `passed`, `output`, `assertions`, `judge`,
  `error`, `duration_ms`, `usage`), and when paired:
  ```json
  "paired": {
    "without_skill": {
      "passed": false,
      "pass_rate": 0.0,
      "output": "the model response",
      "assertions": [{"type": "contains", "value": "foo", "passed": false}],
      "judge": null,
      "error": "",
      "duration_ms": 100,
      "usage": {"prompt_tokens": 80, "completion_tokens": 10, "total_tokens": 90},
      "runs": []
    },
    "delta": 1.0,
    "regression": false,
    "gain": true
  }
  ```
- top-level `summary`:
  `total_cases`, `passed_cases`, `failed_cases`, `error_cases`, `total_runs`,
  `passed_runs`, `failed_runs`, `error_runs`, `pass_rate`, `duration_ms`, `usage`; paired
  summary adds `paired` with `with_skill`/`without_skill` side summaries (`runs`,
  `passed_runs`, `failed_runs`, `error_runs`, `pass_rate`, `duration_ms`, `usage`),
  `delta`, `regressions`, and `gains`.
- top-level `assertion_hygiene` (array, `[]` when no assertions), each entry:
  `case_id`, `index`, `type`, `value`, `passed`, `failed`, `errors`, `status`
  (`always_pass`, `always_fail`, `mixed`, or `unverifiable`).

## Trigger output

`skillvet trigger <path>` evaluates whether a model activates a skill from its
`name` and `description` only (no body, references, or scripts) for labeled queries.

### Trigger manifest

Default manifest: `<skill>/evals/triggers.json`; `--evals <file>` overrides it. Strict
JSON object with required non-empty `cases`; unknown fields are errors:

```json
{
  "cases": [
    {"id": "pdf-invoice", "query": "Extract line items from this PDF", "should_trigger": true, "split": "train"},
    {"id": "write-poem", "query": "Write a haiku about rain", "should_trigger": false, "split": "validation"}
  ]
}
```

- `id` required non-empty and unique; `query` required non-empty; `should_trigger`
  required boolean; optional `split` is exactly `train` or `validation`.
- Each case runs `--runs N` times; request is `POST /chat/completions` with
  `temperature: 0` and system prompt requiring strict JSON
  `{"trigger":true|false,"reason":"..."}`; user message is compact JSON
  `{"name","description","query"}`.
- `trigger_rate = triggered runs / N`; positive cases pass when `trigger_rate >= T`,
  negative cases pass when `trigger_rate < T` (default `T = 0.5`).
- Any run/provider/schema error makes the case error and exits `3` (precedence over `1`).

### Trigger human output

```text
trigger: ok
  pass pdf-invoice (1/1 triggered, positive, train)
  pass write-poem (0/1 triggered, negative, validation)
```

- Header: `trigger: ok` or `trigger: <passed>/<total> cases passed`.
- Per case: `  pass|fail <id> (<triggered>/<runs> triggered, <positive|negative>[, <split>])`
  or `  error <id>: <error>`.
- `-q`/`--quiet` suppresses human stdout; color applies only to `ok`/`pass` green and
  `fail`/`error` red; JSON/help/version never colored.

### Trigger JSON output (`--json`)

Exactly one JSON object plus newline:

```json
{
  "results": [
    {
      "path": "my-skill",
      "cases": [
        {
          "id": "pdf-invoice",
          "should_trigger": true,
          "split": "train",
          "passed": true,
          "trigger_rate": 1.0,
          "error": "",
          "runs": [
            {"triggered": true, "reason": "matches PDF extraction", "error": "", "duration_ms": 12,
             "usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}}
          ]
        }
      ],
      "summary": {
        "total_cases": 1, "passed_cases": 1, "failed_cases": 0, "error_cases": 0,
        "total_runs": 1, "triggered_runs": 1, "error_runs": 0,
        "positive_cases": 1, "positive_passed": 1, "positive_trigger_rate": 1.0,
        "negative_cases": 0, "negative_passed": 0, "negative_trigger_rate": 0.0,
        "splits": [{"split": "train", "cases": 1, "passed": 1, "runs": 1, "triggered_runs": 1, "trigger_rate": 1.0}]
      }
    }
  ]
}
```

`results`, `cases`, `runs`, and `splits` are always arrays (`[]` when empty). `split` is
`""` when absent; `splits` includes only present splits in order `train`, `validation`,
`unsplit`. Positive/negative trigger rates are triggered runs over total runs in that
group (0 when no runs). Pre-case exit-3 errors with `--json` print `{"results":[]}`;
exit-2 config errors print nothing to stdout.

## Compare output

`skillvet compare <current> <baseline>` runs eval cases against two skill directories
and uses a blind LLM judge to compare anonymous outputs without revealing version
identity.

- Eval manifest defaults to `<current>/evals/evals.json`; `--evals <file>` overrides it.
  Same case/input schema as eval; `verify` fields are ignored and never executed.
- Provider flags/env/config match eval, including `--judge-model` (env
  `SKILLVET_LLM_JUDGE_MODEL`, config `judgeModel`, default execution model); no cache.
- Per case, current executes first then baseline, each with its own skill bundle and the
  same user message. Deterministic assertions are evaluated per side (`passed` is true
  when all assertions pass; vacuous true with none).
- Blind judge labels are deterministic by case index: even index maps `A=current,
  B=baseline`; odd index maps `A=baseline, B=current`. The mapping is never sent to the
  judge. Judge user message is compact JSON `{"prompt","output_a","output_b"}` plus
  `expected_output` when present, with no skill names/paths/version labels. Judge response
  must be strict JSON `{"winner":"A"|"B"|"tie","reason":"...","evidence":"..."}` with
  non-empty reason/evidence; winners map back to `current`/`baseline`/`tie`.
- Exit codes: `0` comparison ran with no case errors (regardless of wins/ties), `2`
  usage/config error, `3` prerequisite/input/provider/judge error.

### Compare human output

```text
compare: current 1, baseline 0, ties 0
  current extract-invoice: current output matches expected
```

```text
compare: current 0, baseline 1, ties 0, errors 1
  baseline edge-case: baseline handles malformed rows better
  error broken: compare provider returned HTTP 500
```

- Header: `compare: current <C>, baseline <B>, ties <T>` plus `, errors <E>` when errors > 0.
- Per case: `  current|baseline|tie <id>: <reason>` or `  error <id>: <error>`.
- `-q`/`--quiet` suppresses human stdout; color applies only to labels (`current`/`tie`
  green, `baseline`/`error` red); JSON/help/version never colored.

### Compare JSON output (`--json`)

Exactly one JSON object plus newline:

```json
{
  "current": "current-skill",
  "baseline": "baseline-skill",
  "cases": [
    {
      "id": "extract-invoice",
      "current": {
        "passed": true,
        "output": "The total is 42.00",
        "assertions": [{"type": "contains", "value": "42.00", "passed": true}],
        "duration_ms": 10,
        "usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}
      },
      "baseline": {
        "passed": false,
        "output": "Unable to parse",
        "assertions": [{"type": "contains", "value": "42.00", "passed": false}],
        "duration_ms": 11,
        "usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}
      },
      "winner": "current",
      "reason": "current output matches expected",
      "evidence": "current includes 42.00",
      "error": ""
    }
  ],
  "summary": {"total_cases": 1, "current_wins": 1, "baseline_wins": 0, "ties": 0, "error_cases": 0}
}
```

`cases` and side `assertions` are always arrays; `winner` is `current`, `baseline`,
`tie`, or `""` on error. Pre-case exit-3 errors print the same shape with `cases: []`
and zeroed summary; exit-2 errors print nothing to stdout.


## Non-goals

- Judging skill effectiveness or subjective description quality beyond the spec,
  heuristic lint checks, lexical corpus checks, the review rubric, and the configured
  eval cases.
- Eval caching, tool-using agent execution, verification scripts without
  `--allow-verify-scripts`, or executing `verify` fields in `compare`.
- Other LLM/embedding features, auto-fixing skills, remote registries, web docs.
- License linting/validation (only `license-type` validation exists).
- Recursive skill discovery, stdin validation, or direct `SKILL.md` file arguments.
- Interactive prompts, progress UI, or a pager.
- Authoring-quality judgment beyond deterministic checks and the fixed review rubric;
  human review remains authoritative.
- UTF-8 BOM stripping, NFKC normalization, or metadata value coercion.

## Development

Tests are requirement-driven (TDD): test names reference requirement/acceptance IDs and
assert observable behavior at the validator/lint/audit/review/eval/CLI boundaries. See `docs/spec/` for the
intent brief, clarification log, behavioral specification, context map, implementation
plan, and audit log.
