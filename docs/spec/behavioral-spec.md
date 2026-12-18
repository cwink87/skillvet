# Behavioral Specification — skillcheck

**Scope:** `skillcheck` validates Agent Skills directories against the complete `agentskills.io` specification (hard requirements = errors; selected recommendations = warnings) and exposes a clig.dev-compliant CLI.

**Non-goals:** subjective skill-quality evaluation, auto-fix, network access, recursive discovery, stdin input, direct `SKILL.md` file arguments, interactive prompts, progress UI.

## Functional requirements

### R1 — Path and directory structure

- R1.1 `skillcheck validate` accepts one or more positional paths; each path is a skill directory. Input order is preserved. No recursion or discovery is performed.
- R1.2 A path that does not exist produces error code `path-not-found` and is an **I/O failure**.
- R1.3 A path that exists but is not a directory produces error code `path-not-directory` and is an **I/O failure**.
- R1.4 A skill directory must contain a file named exactly `SKILL.md` (case-sensitive). If absent (including when only `skill.md` exists), produce `skill-md-missing` as a **validation failure**; the message mentions `SKILL.md` (and, when `skill.md` exists, suggests renaming it).
- R1.5 A `SKILL.md` that cannot be read produces `skill-md-unreadable` as an **I/O failure**.
- R1.6 The **parent directory name** is the base name of the cleaned absolute path of the skill directory (symlinks are not resolved).
- R1.7 Optional files/directories (`scripts/`, `references/`, `assets/`, any other content) are permitted and never produce errors.

### R2 — `SKILL.md` framing and frontmatter parsing

- R2.1 Line endings `LF` and `CRLF` are accepted; `CRLF` is normalized to `LF` before parsing, line counting, and token estimation.
- R2.2 The file must begin with a line whose content is exactly `---`. Otherwise produce `frontmatter-missing`.
- R2.3 There must be a subsequent line whose content is exactly `---`. Otherwise produce `frontmatter-unclosed`.
- R2.4 The YAML between the delimiters must be syntactically valid and have no duplicate mapping keys. Otherwise produce `frontmatter-invalid-yaml`.
- R2.5 The parsed frontmatter must be a YAML mapping (not empty/null, sequence, or scalar). Otherwise produce `frontmatter-not-mapping`.
- R2.6 The **body** is all content after the closing delimiter line and its line ending. The body may be empty and has no format restrictions; it produces no errors.
- R2.7 Framing/parsing errors are validation failures. If framing/parsing fails, field and warning checks are not performed.

### R3 — Frontmatter field set

- R3.1 Allowed fields are exactly: `name`, `description`, `license`, `compatibility`, `metadata`, `allowed-tools`.
- R3.2 Every field not in that set produces one `frontmatter-unknown-field` error per unknown field, ordered lexicographically by field name.
- R3.3 After successful parsing, all field rules (R4–R9) and warning checks (R10) are evaluated independently; validation does not stop at the first error.

### R4 — `name` field

- R4.1 `name` is required and must be a string:
  - absent → `name-missing`;
  - present but not a string → `name-type`;
  - empty string → `name-empty` (and no further name checks).
- R4.2 A non-empty string `name` is valid only if all of the following hold; each violated rule produces its own error:
  - length is 1–64 characters (Unicode code points) → `name-too-long` if >64;
  - every character is in `a-z`, `0-9`, or `-` → `name-invalid-characters` (uppercase, Unicode, underscore, spaces, etc. are invalid);
  - does not start with `-` → `name-leading-hyphen`;
  - does not end with `-` → `name-trailing-hyphen`;
  - does not contain `--` → `name-consecutive-hyphens`;
  - equals the parent directory name (R1.6) exactly → `name-directory-mismatch`.
- R4.3 Names of length 64 and names such as `a`, `pdf-processing`, `data-analysis`, `code-review` are valid.

### R5 — `description` field

- R5.1 `description` is required and must be a string:
  - absent → `description-missing`;
  - not a string → `description-type`;
  - empty or whitespace-only → `description-empty` (no length error in this case).
- R5.2 A non-empty `description` must be at most 1024 Unicode code points → `description-too-long` if >1024.
- R5.3 A description of exactly 1024 characters is valid. No heuristic quality warning is emitted.

### R6 — `license` field

- R6.1 `license` is optional. If present it must be a string; otherwise produce `license-type`.
- R6.2 Any string, including the empty string, is valid.

### R7 — `compatibility` field

- R7.1 `compatibility` is optional. If present it must be a string; otherwise produce `compatibility-type`.
- R7.2 If present, it must be 1–500 Unicode code points:
  - zero-length → `compatibility-empty`;
  - >500 characters → `compatibility-too-long`.
- R7.3 Exactly 500 characters is valid. Whitespace-only of length ≥1 is valid.

### R8 — `metadata` field

- R8.1 `metadata` is optional. If present it must be a YAML mapping; null, sequences, scalars, and non-mapping values produce `metadata-type`.
- R8.2 Every key must be a string; each non-string key produces `metadata-non-string-key` (message includes the offending key).
- R8.3 Every value must be a YAML string; each non-string value (number, boolean, null, sequence, mapping) produces `metadata-non-string-value` (message includes the key and explains that values must be strings, e.g. quoted).
- R8.4 An empty mapping is valid. Quoted numeric strings such as `version: "1.0"` are valid.
- R8.5 Multiple offending entries are reported deterministically (sorted by rendered key).

### R9 — `allowed-tools` field

- R9.1 `allowed-tools` is optional. If present it must be a string; otherwise produce `allowed-tools-type`.
- R9.2 If present as a string, it must contain at least one non-whitespace token; tokens may be separated by any whitespace (spaces, tabs, newlines), and leading/trailing/multiple whitespace is allowed. An empty or whitespace-only string produces error `allowed-tools-format`. No client-specific tool-name or tool-syntax validation is performed.

### R10 — Warnings (recommendations; never affect validity or exit code)

- R10.1 **Line count:** if the `SKILL.md` Markdown body line count (R2.6, A9) is ≥500, emit warning `skill-md-too-many-lines`. 499 body lines produces no warning; 500 body lines produces the warning. Frontmatter lines are not counted.
- R10.2 **Estimated tokens:** let `body` be the body (R2.6) and `estimate = floor(rune_count(body) / 4)`. If `estimate >= 5000`, emit warning `body-too-many-tokens`. 19,999 body runes (estimate 4999) produces no warning; 20,000 (estimate 5000) produces the warning.
- R10.3 **File reference extraction and hygiene:** parse Markdown content with a CommonMark-compatible parser and extract references in document order from:
  - inline links/images `[text](dest)` / `![alt](dest)`;
  - reference-style links/images (`[text][id]`, `[text][]`, shortcut `[text]`) resolved through link reference definitions;
  - autolinks (`<https://...>`, `<mailto:...>`);
  - inline/block raw HTML `<a href="...">` and `<img src="...">`;
  - inline code spans whose trimmed content is a **path-like token**;
  - fenced and indented code-block lines whose trimmed content is exactly one **path-like token**.
  A **path-like token** is a single non-empty token with no whitespace, does not start with `-`, contains only `[A-Za-z0-9._/-]`, and either contains `/` or ends with a file extension matching `\.[A-Za-z][A-Za-z0-9]{0,7}`. Code-block lines with multiple tokens (e.g. shell commands) and code-block lines containing Markdown link syntax are not interpreted as references.
  Ignore destinations that are empty, start with `#`, or have a URI scheme (contain `://` or start with `mailto:`). For local destinations, strip any fragment beginning with `#`; do not percent-decode. Then:
  - starts with `/`, a Windows drive prefix `[A-Za-z]:`, or `file:` → warning `reference-absolute` (stop further checks for this reference);
  - cleaned path is `..` or starts with `../` → warning `reference-escapes-root` (stop further checks);
  - directory depth (path segments minus 1) > 1 → warning `reference-too-deep`;
  - target does not exist relative to the skill directory → warning `reference-missing`.
  Identical `(code, source, target)` warnings are emitted once, in first-occurrence order, where `source` is `SKILL.md` for direct references or the referenced file's skill-root-relative path.
- R10.4 **Nested reference chains and cycles:** starting from references in the `SKILL.md` body, traverse existing local Markdown files (`.md` or `.markdown`, case-insensitive) inside the skill root, depth-first in document order:
  - a reference from a referenced file whose target resolves to any file in the current ancestor chain (including `SKILL.md`) emits warning `reference-cycle`; do not emit `reference-chain-too-deep` for that edge and do not traverse it further;
  - any other local reference from a referenced file emits warning `reference-chain-too-deep` (second hop and beyond);
  - references inside referenced files are subject to `reference-absolute`, `reference-escapes-root`, `reference-too-deep`, and `reference-missing` checks as well;
  - non-Markdown targets are not parsed or traversed; they still count as a chain edge when referenced from a referenced file;
  - each referenced Markdown file is parsed at most once for size warnings and nested traversal (diamond references do not duplicate size warnings); cycles are detected via the current ancestor chain;
  - unreadable referenced files are skipped without additional warnings.
- R10.5 **Referenced-file size warnings:** for each traversed referenced Markdown file (first entry only), using the same thresholds as `SKILL.md`:
  - total file line count ≥500 (CRLF normalized; trailing newline does not add an empty line) → warning `reference-file-too-many-lines`;
  - `floor(rune_count(file content) / 4) >= 5000` → warning `reference-file-too-many-tokens`.
  Size warnings are emitted when the file is first entered, before warnings for its own references.
- R10.6 Bare prose paths outside Markdown links/images, autolinks, HTML links/images, inline code spans, and code-block lines are not interpreted.
- R10.7 Warnings are ordered deterministically: `skill-md-too-many-lines`, `body-too-many-tokens`, then reference warnings in depth-first document order; a referenced file's size warnings precede its own reference warnings.

### R11 — Multi-path aggregation

- R11.1 Every supplied path is validated even if an earlier path fails.
- R11.2 Results are emitted in argument order; each result records `path` exactly as supplied.
- R11.3 A result is `valid` only if it has no errors and no I/O failure; warnings do not make it invalid.
- R11.4 Overall validity is true only if every result is valid.

### R12 — Exit codes

- `0`: all supplied paths are valid (warnings allowed).
- `1`: one or more **validation failures**, and no I/O failures.
- `2`: **usage error** (unknown command, unknown flag, missing required path argument, invalid invocation) or unexpected internal CLI error.
- `3`: one or more **I/O failures** (even if validation failures also occurred).
- Help and version requests exit `0`.

### R13 — Commands, flags, help, version

- R13.1 Commands are `validate` and `help`; there is no catch-all default subcommand and no `completion` command.
  - `skillcheck ./my-skill` → unknown command error, exit `2`.
  - Arbitrary abbreviations (`skillcheck val ./my-skill`) are rejected as unknown commands, exit `2`.
  - A close unknown command (edit distance ≤2) includes a suggestion (`Did you mean this? validate`).
- R13.2 `skillcheck validate <path>...` validates each path.
- R13.3 `skillcheck --version` prints `skillcheck 0.1.0` (or the build-time version) to stdout and exits `0`. `--version` is a root-level flag.
- R13.4 `skillcheck` with no arguments prints concise help to stdout and exits `2`.
- R13.5 Full help is shown to stdout with exit `0` for:
  - `skillcheck --help`, `skillcheck -h`, `skillcheck help`;
  - `skillcheck validate --help`, `skillcheck validate -h`, `skillcheck help validate`.
- R13.6 `-h`/`--help` appended to any command shows that command's help and ignores other flags/arguments, exiting `0`.
- R13.7 Concise help includes: program description, usage line, one or two examples, flag summary, and an instruction to pass `--help` for more information.
- R13.8 Full root help includes: description, usage, examples, command list (`validate`, `help`), flags (`-h/--help`, `--version`), and a support/docs URL (`https://github.com/cwink/skillcheck`).
- R13.9 Full `validate` help includes: description, usage (`skillcheck validate <path>...`), examples, flags (`--json`, `-q/--quiet`, `--no-color`, `-h/--help`), exit-code summary, and the support/docs URL.
- R13.10 `validate` accepts `--json`, `-q`/`--quiet`, `--no-color`, `-h`/`--help`; flags are order-independent relative to the subcommand and positional arguments. `--` terminates flag parsing.
- R13.11 `skillcheck validate` with no paths prints an error and concise usage to stderr, stdout is empty, exit `2`.
- R13.12 Unknown flags print an error to stderr, stdout is empty, exit `2`.
- R13.13 Help and version never read or validate skill files.

### R14 — Output contract

- R14.1 Validation reports go to **stdout**. Usage errors/diagnostics go to **stderr**; on usage error stdout is empty.
- R14.2 Human output per path, in result order:
  ```
  <path>: valid
  ```
  or
  ```
  <path>: invalid
  ```
  followed by each error as `  error: <message>` (errors first), then each warning as `  warning: <message>`.
- R14.3 `--json` writes exactly one JSON object followed by a newline to stdout, with no human output and no ANSI escapes:
  ```json
  {
    "valid": false,
    "results": [
      {
        "path": "my-skill",
        "valid": false,
        "errors": [{"code": "name-invalid-characters", "message": "..."}],
        "warnings": [{"code": "reference-missing", "message": "..."}]
      }
    ]
  }
  ```
  Top-level `valid` is true only if all results are valid. `errors` and `warnings` are always arrays (`[]` when empty, never `null`). Key order is not semantically significant. Exit code follows R12.
- R14.4 `-q`/`--quiet` suppresses all human-readable stdout output; exit code and stderr usage errors are unchanged. `--json` output is unaffected by `-q`.
- R14.5 Color is applied only to validation report labels (`valid`, `invalid`, `error:`, `warning:`) and only when enabled:
  - `--no-color` → disabled;
  - otherwise `NO_COLOR` non-empty → disabled;
  - otherwise `FORCE_COLOR` non-empty and not `0` → enabled;
  - otherwise enabled only when stdout is a TTY and `TERM` is not `dumb`.
  When disabled, output contains no ANSI escape sequences.
- R14.6 Output is deterministic: no timestamps, no absolute-path rewriting of `path`, stable finding order.

### R15 — Diagnostics

- R15.1 Every finding has a stable kebab-case `code` and a non-empty human-readable `message`.
- R15.2 Messages are actionable and include concrete context: field/key/target, offending value or count, and limit or allowed set where applicable. Name mismatch messages include both the declared name and the directory name. Missing `SKILL.md` messages include the path. Parse errors include YAML error detail when available.
- R15.3 Malformed input never causes a panic, stack trace, or non-structured crash output.

### R16 — Tooling and quality gates

- R16.1 `mise.toml` pins the Go toolchain (`go = "1.27.4"`) and `golangci-lint = "2.16.0"` and defines tasks `test`, `lint`, `build`. The `build` task produces an executable at `./skillcheck`.
- R16.2 Go module path is `github.com/cwink/skillcheck`. Code dependencies are Go modules in `go.mod`/`go.sum`, not mise-managed binaries.
- R16.3 `mise exec -- go test ./...`, `mise exec -- golangci-lint run`, `mise exec -- go vet ./...`, and `mise run build` (producing `./skillcheck`) succeed.
- R16.4 Tests are requirement-driven: test names reference requirement/acceptance IDs and assert observable behavior at the validator/CLI boundaries, not internal implementation details. Each acceptance test fails before its implementation and passes after.

### R17 — Documentation

- R17.1 `README.md` documents: what the tool is, mise-based build/test/lint commands, usage examples, exit codes, human/JSON output contracts, all validation rules/codes, warning codes, and non-goals.

## Behavioral obligations

### Constraints
- No network access; no filesystem writes; no execution of skill content or bundled scripts.
- File-reference existence checks never stat paths outside the skill root (absolute and escaping targets are warned without stat).
- Only existing local Markdown files inside the skill root are read for nested reference traversal; non-Markdown targets are never parsed.
- ASCII-only skill names; exact directory-name match; no normalization.
- Hard spec requirements are errors; selected recommendations are warnings; warnings never fail validation.

### Invariants
- All supplied paths are validated; results preserve argument order.
- `valid == (len(errors) == 0 && !ioFailure)`; overall `valid` is the conjunction of result validity.
- Exit code precedence: usage `2` (before validation) > I/O `3` > validation `1` > valid `0`.
- Finding codes are stable identifiers; messages are human-readable.
- Output contains no timestamps and is deterministic for identical input/environment.

### Negative requirements
- Must not treat warnings as errors or non-zero exit.
- Must not accept `skill.md` in place of `SKILL.md`.
- Must not accept non-ASCII characters in `name`.
- Must not accept unknown frontmatter fields.
- Must not coerce non-string `metadata` values to strings.
- Must not perform recursive discovery or accept a direct `SKILL.md` file path.
- Must not emit ANSI escapes when color is disabled or in JSON output.
- Must not print stack traces or panic on malformed input.
- Must not read/stat referenced paths that are absolute or escape the skill root.
- Must not traverse non-Markdown referenced files.
- Must not infinitely recurse on reference cycles or re-emit referenced-file size warnings for diamond references.
- Must not accept empty or whitespace-only `allowed-tools` when the field is present.

### Edge cases
- Empty body allowed; empty frontmatter is `frontmatter-not-mapping`; unclosed frontmatter; CRLF; duplicate YAML keys; frontmatter containing `---` only as delimiter.
- Exact boundary values: name length 64/65, description 1024/1025, compatibility 500/501, body line count 499/500, body runes 19,999/20,000, referenced-file line count 499/500, referenced-file runes 19,999/20,000.
- Code-block lines with shell commands or Markdown link syntax are ignored; single path-like tokens are checked.
- Reference-style links resolve through definitions; HTML `<a href>`/`<img src>` are checked; autolinks with external schemes are ignored.
- Reference chains: second hop warns; cycle warns and stops; diamond references parse once; non-Markdown targets are not traversed.
- Multiple violations in one field report multiple errors.
- Whitespace-only description is empty; zero-length compatibility is empty; whitespace-only compatibility is valid.
- Path `.` resolves parent directory name from the absolute path.
- Duplicate paths are validated and reported each time.
- Duplicate identical reference warnings are deduplicated.
- Paths beginning with `-` work after `--`.

### Tie-breaking rules
- Unknown fields sorted lexicographically; metadata violations sorted by rendered key; reference warnings in depth-first document order with dedupe by `(code, source, target)`; referenced-file size warnings before that file's reference warnings; errors before warnings in human output; results in argument order.

### Exception and error handling
- Missing path / non-directory / unreadable `SKILL.md` are reported per-path findings with `valid: false` and I/O failure status; they do not abort other paths.
- Usage errors print to stderr with a corrective hint where possible and exit `2`.
- If both I/O and validation failures occur, exit `3`.
- Unexpected internal errors produce a short stderr message and exit `2`.

## Non-functional requirements

- **Performance:** validation is linear in `SKILL.md` size plus total traversed referenced Markdown size; each referenced Markdown file is parsed at most once; typical skill validates well under 100 ms; no network.
- **Security:** never execute or source skill content/scripts; read-only; no shell invocation; reference stat/read confined to the skill root; no secrets/env beyond color variables.
- **Maintainability:** stable finding codes, deterministic ordering, pure validation boundary, requirement-linked tests, single documented output schema.
- **Portability:** single static Go binary; LF/CRLF input; Linux/macOS/Windows path handling.
- **CLI quality:** follows clig.dev basics: help on `-h`/`--help`, concise help on missing args, stdout/stderr separation, standard flag names, order-independent flags, `--` terminator, no catch-all/abbreviations, `NO_COLOR`/`TERM=dumb`/`--no-color` color handling, exit-code mapping, support URL in help.

## Acceptance criteria

| ID | Requirement | Observable criterion / test idea |
|----|-------------|----------------------------------|
| AC1 | R1.2–R1.3 | Missing path and file path yield `path-not-found` / `path-not-directory` findings marked I/O failure; exit `3` via CLI. |
| AC2 | R1.4, R1.7 | Missing `SKILL.md` yields `skill-md-missing` (mentions `SKILL.md`); lowercase `skill.md` alone rejected with rename hint; extra `scripts/`, `references/`, `assets/`, other files allowed. |
| AC3 | R1.5 | Unreadable `SKILL.md` yields `skill-md-unreadable` and I/O failure (skip when running as root). |
| AC4 | R2.1–R2.7 | Missing/unclosed/invalid/duplicate-key/non-mapping frontmatter produce their codes; CRLF accepted; empty body accepted; no field checks after framing failure. |
| AC5 | R3 | Unknown fields produce sorted `frontmatter-unknown-field` errors; all six allowed fields accepted. |
| AC6 | R4 | Every name rule has a failing and passing case; 64-char valid, 65 invalid; multiple violations reported; mismatch reports both names; ASCII-only rejects Unicode/uppercase. |
| AC7 | R5 | Missing/type/empty/whitespace/too-long cases; 1024 valid, 1025 invalid. |
| AC8 | R6, R7, R9 | Type errors for license/allowed-tools; compatibility 0/1/500/501 boundaries; empty license valid; empty/whitespace-only allowed-tools invalid; multi-whitespace token lists valid. |
| AC9 | R8 | Metadata non-mapping, non-string keys, non-string values (int/float/bool/null/list) rejected; quoted strings and empty map valid; sorted reporting. |
| AC10 | R10.1–R10.2 | 499/500 body lines (frontmatter excluded) and 19,999/20,000 body runes boundaries; warnings do not affect validity. |
| AC11 | R10.3–R10.7 | Inline/reference links, images, autolinks, HTML, inline code, and single-token code-block lines extracted; absolute/escaping/too-deep/missing warn; external URLs/anchors ignored; fragments stripped; deduped; ordering deterministic. |
| AC21 | R10.4 | Nested references traverse Markdown files; second hop warns `reference-chain-too-deep`; cycles warn `reference-cycle` without infinite recursion; non-Markdown targets not traversed; diamond references parse once. |
| AC22 | R10.5 | Referenced Markdown files at 499/500 lines and 19,999/20,000 runes boundaries; `reference-file-too-many-lines` / `reference-file-too-many-tokens` warnings; emitted before nested reference warnings. |
| AC12 | R11 | Multiple paths all validated, order preserved, duplicate paths repeated, overall valid conjunction. |
| AC13 | R12 | Exit codes 0/1/2/3 including precedence of I/O over validation and warnings staying 0. |
| AC14 | R13.1–R13.6 | Command/help/version/no-args/missing-paths/unknown-command suggestion/no-catch-all/no-abbreviation/help-anywhere behavior. |
| AC15 | R13.7–R13.13 | Help content includes required sections/flags/examples/support URL; order-independent flags and `--`; unknown flags to stderr. |
| AC16 | R14.1–R14.3 | Human format exact; JSON parses, schema/arrays/valid fields correct, one object + newline, no ANSI; stdout/stderr separation. |
| AC17 | R14.4–R14.6 | Quiet suppresses human stdout but not JSON; FORCE_COLOR/NO_COLOR/--no-color/non-TTY color behavior; deterministic output. |
| AC18 | R15 | Messages include limits/values/both names/path; malformed inputs do not panic or print stack traces. |
| AC19 | R16 | mise config pins tools and tasks; test/vet/lint/build commands succeed via mise. |
| AC20 | R17 | README covers usage, exit codes, output contracts, rule/warning codes, non-goals. |

## Assumptions

See `clarification-log.md` assumptions A1–A19.

## Glossary

- **Skill:** A directory containing a `SKILL.md` file and optional supporting files.
- **SKILL.md:** Required metadata + instructions file; exact case-sensitive filename.
- **Frontmatter:** YAML mapping delimited by `---` lines at the start of `SKILL.md`.
- **Body:** Content after the closing frontmatter delimiter.
- **Parent directory name:** Base name of the cleaned absolute path of the skill directory.
- **Error:** A hard-requirement violation; makes a result invalid.
- **Warning:** A recommendation violation; does not affect validity or exit code.
- **Validation failure:** Any error finding (exit `1` unless an I/O failure occurred).
- **I/O failure:** Failure to access the path or read `SKILL.md` (exit `3`).
- **Usage error:** Invalid CLI invocation (exit `2`).
- **Finding:** A `{code, message}` pair in errors or warnings.
- **One level deep:** A referenced path with at most one directory component (e.g. `references/REFERENCE.md`); deeper paths warn.
- **Estimated tokens:** `floor(rune_count(body) / 4)` (or `floor(rune_count(file content) / 4)` for referenced Markdown files).
- **Path-like token:** A single non-empty token with no whitespace, not starting with `-`, containing only `[A-Za-z0-9._/-]`, and either containing `/` or ending with a file extension matching `\.[A-Za-z][A-Za-z0-9]{0,7}`.
- **Referenced Markdown file:** An existing local `.md`/`.markdown` file inside the skill root reached by a reference from `SKILL.md` or another referenced Markdown file.
- **Reference chain:** The path of references from `SKILL.md` to a referenced file and, if present, onward to another file. Direct references are one level; references from a referenced file are second-hop chain edges.
- **Reference cycle:** A reference whose target is any file already in the current ancestor chain, including `SKILL.md`.
