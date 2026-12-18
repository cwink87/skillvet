# skillcheck

`skillcheck` is a Go CLI that validates Agent Skills directories against the complete
[agentskills.io specification](https://agentskills.io/specification) and follows the
[Command Line Interface Guidelines](https://clig.dev/).

Hard specification requirements are reported as **errors** and fail validation. Selected
objective recommendations are reported as **warnings** and never fail validation.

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
skillcheck --help
skillcheck validate --help
skillcheck --version
```

Each positional path must be a skill directory containing a `SKILL.md` file. Paths are
validated in argument order. There is no recursive discovery, no stdin input, and no
direct `SKILL.md` file-path argument.

### Flags

| Flag | Description |
|------|-------------|
| `--json` | Print one machine-readable JSON document to stdout (disables human output and color). |
| `-q`, `--quiet` | Suppress all human-readable stdout output; exit code and stderr usage errors remain. Does not suppress `--json`. |
| `--no-color` | Disable color output. |
| `-h`, `--help` | Show help. Works on the root command and `validate`, and ignores other arguments. |
| `--version` | Print `skillcheck 0.1.0` and exit `0` (root flag). |

Flags are order-independent relative to the subcommand and positional arguments. `--`
terminates flag parsing.

Color is enabled only when all of the following hold: `--no-color` is absent,
`NO_COLOR` is unset/empty, `FORCE_COLOR` is unset/empty/`0` **or** stdout is a TTY
with `TERM != dumb`. JSON output is never colored. Help/version output is never colored.

## Exit codes

| Code | Meaning |
|------|---------|
| `0` | All supplied paths are valid (warnings allowed). |
| `1` | One or more **validation failures** (invalid skill content), and no I/O failures. |
| `2` | Usage error (unknown command, unknown flag, missing required path argument) or unexpected internal CLI error. |
| `3` | One or more **I/O failures** (path missing, path not a directory, `SKILL.md` unreadable), even if validation failures also occurred. |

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

## Non-goals

- Judging skill effectiveness or subjective description quality beyond the spec.
- Auto-fixing skills, network calls, remote registries, LLM evaluation, web docs.
- Recursive skill discovery, stdin validation, or direct `SKILL.md` file arguments.
- Interactive prompts, progress UI, or a pager.
- Subjective recommendations: description "what and when" phrasing, recommended body
  sections, script quality, and whether `compatibility` is necessary.
- UTF-8 BOM stripping, NFKC normalization, or metadata value coercion.

## Development

Tests are requirement-driven (TDD): test names reference requirement/acceptance IDs and
assert observable behavior at the validator/CLI boundaries. See `docs/spec/` for the
intent brief, clarification log, behavioral specification, context map, implementation
plan, and audit log.
