# skillcheck

`skillcheck` is a Go CLI that validates Agent Skills directories against the complete
[agentskills.io specification](https://agentskills.io/specification) and follows the
[Command Line Interface Guidelines](https://clig.dev/).

Hard specification requirements are reported as **errors** and fail validation. Selected
objective recommendations are reported as **warnings** and never fail validation.
`skillcheck lint` is a separate advisory heuristic layer for softer authoring guidance;
it never changes `validate` output or exit codes. `skillcheck audit` adds corpus-level
checks across multiple explicit skill directories.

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
mise run build   # writes ./skillcheck
```

`mise run build` writes the executable to `./skillcheck` in the repository root.
You can also build it directly:

```sh
mise exec -- go build -o skillcheck ./cmd/skillcheck
```

## Usage

```sh
skillcheck validate ./my-skill
skillcheck validate ./skill-a ./skill-b
skillcheck validate --json ./my-skill
skillcheck validate -q ./my-skill
skillcheck lint ./my-skill
skillcheck lint --strict ./my-skill
skillcheck lint --json ./my-skill
skillcheck audit ./skill-a ./skill-b
skillcheck audit --strict ./skill-a ./skill-b
skillcheck audit --json ./skill-a ./skill-b
skillcheck --help
skillcheck validate --help
skillcheck lint --help
skillcheck audit --help
skillcheck --version
```

Each positional path must be a skill directory containing a `SKILL.md` file. Paths are
processed in argument order. There is no recursive discovery, no stdin input, and no
direct `SKILL.md` file-path argument. `validate` checks spec compliance; `lint` requires
a parseable `SKILL.md` and emits advisory heuristic findings; `audit` compares multiple
explicit skill directories (duplicate paths deduped by cleaned absolute path).

### Flags

| Flag | Description |
|------|-------------|
| `--json` | Print one machine-readable JSON document to stdout (disables human output and color). |
| `-q`, `--quiet` | Suppress all human-readable stdout output; exit code and stderr usage errors remain. Does not suppress `--json`. |
| `--no-color` | Disable color output. |
| `--strict` | Lint/audit only: exit `1` when any lint/audit finding is emitted. |
| `-h`, `--help` | Show help. Works on the root command, `validate`, and `lint`, and ignores other arguments. |
| `--version` | Print `skillcheck 0.1.0` and exit `0` (root flag). |

Persistent flags (`--json`, `-q/--quiet`, `--no-color`) are order-independent relative
to the subcommand and positional arguments. `--strict` and positional arguments are
order-independent after the `lint` or `audit` subcommand. `--` terminates flag parsing.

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

Help and version requests exit `0`. `skillcheck` with no arguments prints concise help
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
Findings are ordered: description, body, scripts (sorted path), reference focus (DFS
document order); duplicate `(code, evidence)` findings are emitted once.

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

## Non-goals

- Judging skill effectiveness or subjective description quality beyond the spec,
  heuristic lint checks, and lexical corpus checks.
- LLM/network review, embeddings, auto-fixing skills, remote registries, web docs.
- License linting/validation (only `license-type` validation exists).
- Recursive skill discovery, stdin validation, or direct `SKILL.md` file arguments.
- Interactive prompts, progress UI, or a pager.
- Subjective recommendations not covered by heuristics: whether `compatibility` is
  necessary, whether reference content is truly focused, and script semantic quality.
- UTF-8 BOM stripping, NFKC normalization, or metadata value coercion.

## Development

Tests are requirement-driven (TDD): test names reference requirement/acceptance IDs and
assert observable behavior at the validator/lint/audit/CLI boundaries. See `docs/spec/` for the
intent brief, clarification log, behavioral specification, context map, implementation
plan, and audit log.
