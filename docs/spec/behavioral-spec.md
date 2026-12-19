# Behavioral Specification — skillvet

**Scope:** `skillvet` validates Agent Skills directories against the complete `agentskills.io` specification (hard requirements = errors; selected recommendations = warnings), provides a separate advisory heuristic lint layer via `skillvet lint`, provides corpus-level checks via `skillvet audit`, provides opt-in LLM-assisted rubric review via `skillvet review`, provides single-run LLM behavioral evaluation via `skillvet eval`, and exposes a clig.dev-compliant CLI.

**Non-goals:** auto-fix, license linting, embeddings, remote registries, web documentation, recursive skill discovery, stdin input, direct `SKILL.md` file arguments, interactive prompts, progress UI, tool-using agent execution, eval caching, and verification scripts without explicit opt-in. `validate`, `lint`, and `audit` perform no network access.

## Functional requirements

### R1 — Path and directory structure

- R1.1 `skillvet validate` accepts one or more positional paths; each path is a skill directory. Input order is preserved. No recursion or discovery is performed.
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
  - `skillvet ./my-skill` → unknown command error, exit `2`.
  - Arbitrary abbreviations (`skillvet val ./my-skill`) are rejected as unknown commands, exit `2`.
  - A close unknown command (edit distance ≤2) includes a suggestion (`Did you mean this? validate`).
- R13.2 `skillvet validate <path>...` validates each path.
- R13.3 `skillvet --version` prints `skillvet 0.1.0` (or the build-time version) to stdout and exits `0`. `--version` is a root-level flag.
- R13.4 `skillvet` with no arguments prints concise help to stdout and exits `2`.
- R13.5 Full help is shown to stdout with exit `0` for:
  - `skillvet --help`, `skillvet -h`, `skillvet help`;
  - `skillvet validate --help`, `skillvet validate -h`, `skillvet help validate`.
- R13.6 `-h`/`--help` appended to any command shows that command's help and ignores other flags/arguments, exiting `0`.
- R13.7 Concise help includes: program description, usage line, one or two examples, flag summary, and an instruction to pass `--help` for more information.
- R13.8 Full root help includes: description, usage, examples, command list (`validate`, `help`), flags (`-h/--help`, `--version`), and a support/docs URL (`https://github.com/cwink87/skillvet`).
- R13.9 Full `validate` help includes: description, usage (`skillvet validate <path>...`), examples, flags (`--json`, `-q/--quiet`, `--no-color`, `-h/--help`), exit-code summary, and the support/docs URL.
- R13.10 `validate` accepts `--json`, `-q`/`--quiet`, `--no-color`, `-h`/`--help`; flags are order-independent relative to the subcommand and positional arguments. `--` terminates flag parsing.
- R13.11 `skillvet validate` with no paths prints an error and concise usage to stderr, stdout is empty, exit `2`.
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

- R16.1 `mise.toml` pins the Go toolchain (`go = "1.27.4"`) and `golangci-lint = "2.16.0"` and defines tasks `test`, `lint`, `build`. The `build` task produces an executable at `./skillvet`.
- R16.2 Go module path is `github.com/cwink87/skillvet`. Code dependencies are Go modules in `go.mod`/`go.sum`, not mise-managed binaries.
- R16.3 `mise exec -- go test ./...`, `mise exec -- golangci-lint run`, `mise exec -- go vet ./...`, and `mise run build` (producing `./skillvet`) succeed.
- R16.4 Tests are requirement-driven: test names reference requirement/acceptance IDs and assert observable behavior at the validator/CLI boundaries, not internal implementation details. Each acceptance test fails before its implementation and passes after.

### R17 — Documentation

- R17.1 `README.md` documents: what the tool is, mise-based build/test/lint commands, usage examples, exit codes, human/JSON output contracts, all validation rules/codes, warning codes, lint rules/confidence/evidence schema, and non-goals.

## Lint layer (heuristics; separate from validation)

`skillvet lint` is a separate advisory heuristic layer. It does not emit validation errors or change `validate` behavior, output, or exit codes.

### L1 — Inputs and prerequisites

- L1.1 `skillvet lint` accepts one or more positional skill directory paths; input order is preserved. No recursive discovery or direct `SKILL.md` file arguments.
- L1.2 Each path must exist, be a directory, contain a readable `SKILL.md`, and have parseable frontmatter framing/YAML mapping (same parser as `validate`). Field-level validation errors (e.g. name mismatch, missing description) do **not** block linting.
- L1.3 A prerequisite failure prints `error: <message>` to stderr, omits that path from lint results, continues other paths, and causes exit `3`. Usage errors exit `2`.
- L1.4 If `description` is absent, non-string, empty, or whitespace-only, description heuristics are skipped. All other heuristics still run on the parsed document.

### L2 — Lint finding model

- L2.1 Every finding has a stable kebab-case `code`, non-empty `message`, `confidence` (`high`, `medium`, or `low`), and non-empty `evidence`.
- L2.2 Findings are advisory warnings only; there are no lint errors.
- L2.3 Findings are deterministic and ordered by rule group: description, body, scripts, reference focus; within body by L4 rule order; within scripts by sorted skill-root-relative path; within reference focus by depth-first document order, then skill-level L6.3.
- L2.4 Duplicate findings with the same `(code, evidence)` within a path are emitted once.

### L3 — Description quality heuristics

Apply only when L1.4 is satisfied (present non-whitespace string). Evidence is `description: "<value>"`, truncated to the first 80 Unicode code points followed by `...` when longer.

- L3.1 `description-too-short` — trimmed description has fewer than 40 Unicode code points. Confidence: `medium`. Message states the length and 40-character threshold.
- L3.2 `description-missing-when` — lowercased description contains none of `when`, `whenever`, `use this skill`, `use for`, `use to`, `trigger`. Confidence: `medium`. Message asks to describe when to use the skill.
- L3.3 `description-not-imperative` — trimmed lowercased description starts with one of `this skill`, `a skill`, `the skill`, `it `, `helps`, `provides`, `allows`, `enables`. Confidence: `low`. Message suggests imperative phrasing and names the matched prefix.

### L4 — Body structure heuristics

- L4.1 If the body is empty or whitespace-only, emit only `body-empty` (confidence `high`, evidence `body is empty`) and skip L4.2–L4.8.
- L4.2 `body-missing-headings` — non-empty body has no Markdown heading (ATX or setext). Confidence: `low`. Evidence: `body has no headings`.
- L4.3 `body-missing-steps` — body has no ordered list and no heading whose text (case-insensitive) contains `step`, `workflow`, `procedure`, `instructions`, or `how to`. Confidence: `medium`. Evidence: `body: no step-like content`.
- L4.4 `body-missing-examples` — body has no fenced/indented code block and lowercased body contains none of `example`, `e.g.`, `sample`, `demo`. Confidence: `medium`. Evidence: `body: no examples`.
- L4.5 `body-missing-edge-cases` — lowercased body contains none of `edge case`, `error`, `troubleshoot`, `common issue`, `gotcha`, `limitation`, `failure`, `fallback`. Confidence: `low`. Evidence: `body: no edge-case guidance`.
- L4.6 `body-missing-grounding` — lowercased body has no ASCII alphanumeric word token starting with any of `read`, `file`, `path`, `input`, `schema`, `definition`, `inspect`, `parse`, `source`, `repositor`, `repo`, `director`, `load`, `open`, `config`, `document`, `data`. Confidence: `low`. Evidence: `body: no grounding guidance`. Message asks to explain how to identify or read inputs, files, schemas, or definitions.
- L4.7 `body-missing-verification` — lowercased body has no ASCII alphanumeric word token starting with any of `verif`, `validat`, `check`, `test`, `confirm`, `assert`, `lint`. Confidence: `low`. Evidence: `body: no verification guidance`. Message asks to include a verification or validation step.
- L4.8 `body-missing-recovery` — lowercased body has no ASCII alphanumeric word token starting with any of `error`, `fail`, `fallback`, `recover`, `retry`, `troubleshoot`, `exception`. Confidence: `low`. Evidence: `body: no recovery guidance`. Message asks to include failure, fallback, or recovery guidance.
- Rule order: L4.2, L4.3, L4.4, L4.5, L4.6, L4.7, L4.8.

### L5 — Script hygiene heuristics

Scope: regular files under `scripts/` recursively, sorted by skill-root-relative slash path. Missing `scripts/` produces no findings. Unreadable files are skipped for content rules; executable-bit rules still apply. On Windows, executable-bit checks are skipped.

Known script extensions: `.sh`, `.bash`, `.zsh`, `.py`, `.js`, `.mjs`, `.ts`, `.rb`, `.pl`, `.ps1` (case-insensitive). Known shebang extensions exclude `.ps1`. A file is a shell script if its extension is `.sh`/`.bash`/`.zsh` or its first-line shebang contains `sh`, `bash`, or `zsh`.

- L5.1 `script-not-executable` — regular file under `scripts/` has no execute bit (`mode & 0111 == 0`, non-Windows). Confidence: `high`. Evidence: relative path.
- L5.2 `script-missing-shebang` — file has a known shebang extension and first line does not start with `#!`. Confidence: `high`. Evidence: relative path.
- L5.3 `script-shell-missing-error-handling` — shell script content contains neither `set -e` nor `set -o errexit`. Confidence: `low`. Evidence: relative path.
- L5.4 `script-missing-usage` — known script extension file lowercased content contains neither `usage` nor `--help`. Confidence: `low`. Evidence: relative path.
- Rule order per file: L5.1, L5.2, L5.3, L5.4.

### L6 — Reference focus heuristics

Traverse existing local `.md`/`.markdown` files inside the skill root reachable from `SKILL.md` references using the same extraction/classification/traversal rules as R10.3–R10.4 (depth-first document order, each file once, cycles stop, non-Markdown targets skipped). No size/chain warnings are emitted by lint (those remain in `validate`).

- L6.1 `reference-file-no-headings` — referenced Markdown file is non-empty and has no Markdown heading. Confidence: `low`. Evidence: relative path.
- L6.2 `reference-file-many-sections` — referenced Markdown file has more than 8 headings of level 1 or 2. Confidence: `low`. Evidence: relative path.
- L6.3 `reference-missing-load-guidance` — if at least one existing referenced Markdown file is traversed by L6, and the lowercased `SKILL.md` body has no ASCII alphanumeric word token starting with any of `read`, `load`, `consult`, `when`, `whenever`, `before`, `after`, `if`, `need`, `detail`, emit one finding. Confidence: `low`. Evidence: `body: no reference load guidance`. Message asks to say when or why to load referenced files.
- Rule order: per file in depth-first document order L6.1 then L6.2; then skill-level L6.3 once after all per-file findings.

### L7 — Lint exit codes

- `0`: lint ran successfully (findings allowed) without `--strict`.
- `1`: `--strict` was passed and at least one finding was emitted.
- `2`: usage error (unknown flag/command, missing path argument, invalid invocation).
- `3`: one or more prerequisite/I/O failures (L1.3); takes precedence over `--strict` exit `1`.
- Help and version requests exit `0`.

### L8 — Lint CLI and output

- L8.1 Command: `skillvet lint <path>...`; flags: `--strict` (lint-local), `--json`, `-q/--quiet`, `--no-color`, `-h/--help`. `--strict` and positional args are order-independent after the `lint` subcommand.
- L8.2 Human output per successfully linted path:
  - no findings: `<path>: ok`;
  - one finding: `<path>: 1 finding`;
  - multiple findings: `<path>: N findings`;
  - each finding: `  warning [<code>] (<confidence>): <message> (<evidence>)`.
- L8.3 `--json` writes exactly one JSON object plus newline to stdout:
  ```json
  {
    "results": [
      {
        "path": "my-skill",
        "findings": [
          {"code": "description-too-short", "message": "...", "confidence": "medium", "evidence": "description: \"Helps with PDFs.\""}
        ]
      }
    ]
  }
  ```
  `findings` is always an array (`[]` when empty). Results are in argument order; prerequisite-failed paths are omitted. No human output or ANSI in JSON. With `-q`, JSON is still printed.
- L8.4 `-q/--quiet` suppresses human-readable stdout output; exit codes and stderr errors remain.
- L8.5 Color applies only to human lint labels (`ok`, `warning`) under the same color-enable rules as R14.5; JSON/help/version are never colored.
- L8.6 Help/version never lint files. `skillvet help lint`, `skillvet lint --help`, and `-h` show lint help including usage, examples, flags (`--strict`, `--json`, `-q/--quiet`, `--no-color`, `-h/--help`), exit codes, and support URL.
- L8.7 Root help/concise help list the `lint` command. Unknown commands/flags follow the same clig.dev error behavior as R13.

## Corpus audit layer (`skillvet audit`)

`skillvet audit` compares multiple skill directories for corpus-level hygiene issues. It is separate from `validate` and `lint`; `validate` and `lint` behavior/output/exit codes are unchanged.

### C1 — Inputs and prerequisites

- C1.1 `skillvet audit` accepts one or more positional skill directory paths (no recursive discovery, no direct `SKILL.md` file arguments).
- C1.2 Deduplicate paths by cleaned absolute path, keeping the first supplied path as the display label. Input order does not affect finding order.
- C1.3 Each skill must exist, be a directory, contain a readable `SKILL.md`, and have parseable frontmatter framing/YAML mapping (same parser as `validate`). Field-level validation errors do not block auditing.
- C1.4 A prerequisite failure prints `error: <message>` to stderr, omits that skill from analysis, continues other paths, and causes exit `3`. Usage errors exit `2`.
- C1.5 Skills are analyzed in ascending order of cleaned absolute path; each finding's `skills` array contains the display paths sorted by cleaned absolute path.

### C2 — Audit finding model

- C2.1 Every finding has a stable kebab-case `code`, non-empty `message`, `confidence` (`high`, `medium`, or `low`), non-empty `evidence`, and non-empty `skills` array of involved display paths.
- C2.2 Findings are advisory warnings only; there are no audit errors.
- C2.3 Findings are ordered by check group: `duplicate-name`, `metadata-key-conflict`, `description-duplicate`, `description-similar`, `duplicate-trigger-phrase`; within a group deterministically by name/key/pair/phrase as specified below.
- C2.4 Duplicate findings with the same `(code, evidence, skills)` are emitted once.

### C3 — Duplicate skill name

- C3.1 Consider skills whose `name` is a present non-empty string (skip missing/non-string/empty names).
- C3.2 If two or more skills declare the same exact `name`, emit one `duplicate-name` finding per name, confidence `high`.
- C3.3 Message: `skill name "<name>" is declared by <N> skills`. Evidence: `name: "<name>"`. `skills`: all skills declaring that name, sorted. Findings sorted by name.

### C4 — Metadata key value conflict

- C4.1 Consider only `metadata` mappings with string keys and string values; skip non-mapping metadata and non-string entries (validation owns those errors).
- C4.2 For each metadata key, collect distinct string values across skills that declare the key. If a key has more than one distinct value across skills, emit one `metadata-key-conflict` finding per key, confidence `low`.
- C4.3 Message: `metadata key "<key>" has conflicting values across <N> skills`. Evidence: `metadata.<key>: "<value1>", "<value2>"` with distinct values sorted lexicographically. `skills`: all skills declaring the key with a string value, sorted. Findings sorted by metadata key. Identical values across skills do not warn.

### C5 — Description duplicate and similarity

- C5.1 Tokenization for descriptions: lowercase; split on any non-ASCII-alphanumeric character; drop stopwords (`a, an, and, are, as, at, be, by, can, do, does, for, from, in, into, is, it, of, on, or, should, skill, skills, that, the, this, to, use, used, user, users, using, when, whenever, will, with, you, your`); keep order-independent token set.
- C5.2 Consider skills with a present string description whose token set is non-empty; skip absent/non-string/empty descriptions.
- C5.3 `description-duplicate`: two skills have identical non-empty token sets → one finding per pair, confidence `high`. Message: `descriptions of "<labelA>" and "<labelB>" are duplicates`. Evidence: `normalized description: "<tokens joined by space>"` (truncated to 80 code points + `...`). `skills`: [pathA, pathB].
- C5.4 `description-similar`: for each pair with both token sets having at least 3 tokens, not already a duplicate, and Jaccard similarity `|intersection| / |union| >= 0.6` → one finding per pair, confidence `medium`. Message: `descriptions of "<labelA>" and "<labelB>" are similar (Jaccard <score>)` with score formatted `%.2f`. Evidence: `jaccard=<score>`. `skills`: [pathA, pathB].
- C5.5 `<label>` is the skill's declared non-empty `name` if present, otherwise its display path. Pair findings are ordered by first skill path, then second skill path; `description-duplicate` findings precede `description-similar` findings.

### C6 — Duplicate trigger phrase

- C6.1 Extract trigger phrases from each present string description using case-insensitive marker regex `\b(use this skill when|use when|whenever|when|use this skill for|use for|use to)\b`: for each marker occurrence, take the text after the marker up to the next `.`, `!`, `?`, `;`, or newline (or end). Tokenize with C5.1 stopwords; if the normalized phrase has at least 2 tokens, record the phrase (joined by single spaces) for that skill. Deduplicate phrases per skill.
- C6.2 If two or more skills share the same normalized trigger phrase, emit one `duplicate-trigger-phrase` finding per phrase, confidence `medium`.
- C6.3 Message: `trigger phrase "<phrase>" is shared by <N> skills`. Evidence: `trigger phrase: "<phrase>"`. `skills`: all skills with that phrase, sorted. Findings sorted by phrase.

### C7 — Audit exit codes

- `0`: audit ran successfully (findings allowed) without `--strict`.
- `1`: `--strict` was passed and at least one finding was emitted.
- `2`: usage error (unknown flag/command, missing path argument, invalid invocation).
- `3`: one or more prerequisite/I/O failures (C1.4); takes precedence over `--strict` exit `1`.
- Help and version requests exit `0`.

### C8 — Audit CLI and output

- C8.1 Command: `skillvet audit <path>...`; flags: `--strict` (audit-local), `--json`, `-q/--quiet`, `--no-color`, `-h/--help`. `--strict` and positional args are order-independent after the `audit` subcommand.
- C8.2 Human output:
  - no findings: `audit: ok`;
  - one finding: `audit: 1 finding`;
  - multiple findings: `audit: N findings`;
  - each finding: `  warning [<code>] (<confidence>): <message> (<evidence>; skills: <comma-separated skills>)`.
- C8.3 `--json` writes exactly one JSON object plus newline to stdout:
  ```json
  {
    "findings": [
      {
        "code": "duplicate-name",
        "message": "...",
        "confidence": "high",
        "evidence": "name: \"pdf-tools\"",
        "skills": ["path/a", "path/b"]
      }
    ]
  }
  ```
  `findings` and `skills` are always arrays (`[]` when empty). No human output or ANSI in JSON. With `-q`, JSON is still printed.
- C8.4 `-q/--quiet` suppresses human-readable stdout output; exit codes and stderr errors remain.
- C8.5 Color applies only to human audit labels (`ok`, `warning`) under the same color-enable rules as R14.5; JSON/help/version are never colored.
- C8.6 Help/version never audit files. `skillvet help audit`, `skillvet audit --help`, and `-h` show audit help including usage, examples, flags (`--strict`, `--json`, `-q/--quiet`, `--no-color`, `-h/--help`), exit codes, and support URL.
- C8.7 Root help/concise help list the `audit` command. Missing audit paths print an error and concise audit usage to stderr, stdout empty, exit `2`. Unknown commands/flags follow R13 behavior.

## LLM review layer (`skillvet review`)

`skillvet review <path>` is an opt-in LLM-assisted rubric review. It is separate from `validate`, `lint`, and `audit`, which remain unchanged. No network access occurs unless the user invokes `review` with a configured provider.

### V1 — Inputs and prerequisites

- V1.1 `review` accepts exactly one positional skill directory path. Missing or extra arguments are usage errors (exit `2`).
- V1.2 The path must exist, be a directory, contain a readable `SKILL.md`, and have parseable frontmatter framing/YAML mapping (same parser as `validate`). Field-level validation errors do not block review.
- V1.3 A prerequisite or provider failure prints `error: <message>` to stderr, omits the result, and exits `3` (precedence over `--strict` exit `1`). With `--json`, stdout is `{"results":[]}` plus newline; human stdout is empty.
- V1.4 No other command performs network calls; `review` is opt-in.

### V2 — Provider configuration and request

- V2.1 Provider is an OpenAI-compatible HTTP chat completions endpoint.
- V2.2 Base URL and model come from flags `--base-url` / `--model`, falling back to env vars `SKILLVET_LLM_BASE_URL` / `SKILLVET_LLM_MODEL` and then config values; see LC8–LC12. Flags override env and config.
- V2.3 API key comes from `--api-key-file` (trimmed file content) if provided, otherwise env `SKILLVET_LLM_API_KEY`. If neither is set, no `Authorization` header is sent. Secrets are never accepted as flags.
- V2.4 Missing base URL or model is a configuration/usage error: stderr message with guidance, stdout empty, exit `2`. Unreadable `--api-key-file` is an input/I/O error: stderr message, exit `3`.
- V2.5 Endpoint: trim trailing `/` from base URL; if it ends with `/chat/completions`, use as-is, otherwise append `/chat/completions`. `POST` JSON body: `{"model":"...","temperature":0,"messages":[{"role":"system","content":"..."},{"role":"user","content":"..."}]}`. `Authorization: Bearer <key>` when key is non-empty; `Content-Type: application/json`.
- V2.6 Timeout resolution follows LC10 (`--timeout` > `SKILLVET_LLM_TIMEOUT` > config `timeout` > `60s`); non-positive or invalid explicit values are usage/config errors (exit `2`). The HTTP request uses this timeout.
- V2.7 Provider failures (network error, timeout, non-2xx HTTP status, invalid JSON envelope, missing `choices[0].message.content`, invalid content JSON/schema) are reported to stderr and exit `3`.

### V3 — Review content bundle

- V3.1 Build a file manifest of all regular files under the skill root recursively, sorted by skill-root-relative slash path. Each manifest entry has `path`, `size` (original bytes), `kind` (`skill-md`, `script`, `markdown`, or `other`), `included`, and `truncated`.
- V3.2 Content is included, in order, for:
  1. `SKILL.md` (always first; kind `skill-md`);
  2. referenced Markdown files reachable from `SKILL.md` using R10.3–R10.4 extraction/traversal rules (depth-first document order, each once, cycles stop, non-Markdown skipped; kind `markdown`);
  3. regular files under `scripts/` recursively, sorted by relative path (kind `script`), when they are text.
  Text means valid UTF-8 with no NUL byte; non-text script files are omitted from content but remain in the manifest (`included: false`). Duplicate paths are included once.
- V3.3 Per-file content cap: 65,536 bytes; total included content cap: 262,144 bytes across files in V3.2 order. Truncate on a UTF-8 rune boundary. A partially included file has `included: true`, `truncated: true`; a file skipped because the total budget is exhausted has `included: false`, `truncated: false`.
- V3.4 User message content is the compact JSON of `{"manifest":[...],"files":[{"path":"...","content":"..."}]}`. The bundle does not include the absolute skill path.

### V4 — Rubrics and prompt

- V4.1 System prompt version is `2` and defines these rubric IDs in order:
  - `description-what-when` — description explains what the skill does, when to use it, and includes relevant keywords;
  - `body-sections` — body has step-by-step instructions, examples of inputs/outputs, and common edge cases;
  - `compatibility-necessity` — present `compatibility` is justified by specific environment requirements (no finding if absent);
  - `script-quality` — scripts are self-contained or document dependencies, include helpful error messages, and handle edge cases (no finding if no scripts);
  - `reference-focus` — referenced files are focused and reasonably sized (no finding if no references);
  - `split-advice` — long `SKILL.md` content should be moved into referenced files (no finding when short);
  - `grounding-verification` — body explains how to identify or read inputs, files, schemas, or definitions and how to verify outputs before finishing;
  - `scope-coherence` — the skill covers one coherent unit of work that is neither too narrow nor too broad;
  - `trigger-precision` — description states what the skill does and when to use it, is pushy about applicable contexts, and excludes near-miss contexts;
  - `recovery-gotchas` — skill includes failure/recovery guidance, edge cases, and environment-specific gotchas;
  - `reference-load-guidance` — referenced files are focused and `SKILL.md` says when or why to load each one.
  License review is excluded.
- V4.2 The system prompt instructs the model to return only a JSON object with a `findings` array whose items have `rubric_id`, `severity` (`warning` or `info`), `confidence` (`high`, `medium`, or `low`), `evidence` (quoted excerpt or location), and `suggestion`; return `{"findings":[]}` when nothing is wrong; do not invent files; no markdown fences.

### V5 — Response validation and findings

- V5.1 Model response content must parse as a JSON object containing a `findings` array (missing or null `findings` is an error). Unknown extra fields are ignored.
- V5.2 Every finding must have a known `rubric_id` (V4.1), `severity` in `warning|info`, `confidence` in `high|medium|low`, and non-empty `evidence` and `suggestion`. Any violation is a provider/schema error (exit `3`).
- V5.3 Findings are deduplicated by `(rubric_id, severity, confidence, evidence, suggestion)` and sorted by rubric ID order from V4.1, then evidence, suggestion, severity, confidence lexicographically.
- V5.4 `{"findings":[]}` is valid and yields a result with no findings.

### V6 — Caching

- V6.1 Caching is enabled by default unless `--no-cache` is passed.
- V6.2 Cache directory: `$XDG_CACHE_HOME/skillvet/review` when `XDG_CACHE_HOME` is non-empty, else `$HOME/.cache/skillvet/review` when `HOME` is non-empty; if neither is set, caching is disabled.
- V6.3 Cache key follows LC12: SHA-256 hex of cache-key version, prompt version, model, normalized base URL, bundle JSON, canonical effective custom headers (case-insensitive names), and canonical effective request extensions; API keys and unused model overrides are excluded, and pre-customization keys are ignored. Cache file `<cacheDir>/<key>.json` stores normalized `{"findings":[...]}` JSON with mode `0600`.
- V6.4 A cache hit skips the HTTP request and uses the validated cached findings. Missing/corrupt/invalid cache entries are treated as misses and overwritten on success. Cache read/write errors are best-effort and never fail review.
- V6.5 `--no-cache` skips both cache read and write.

### V7 — Review exit codes

- `0`: review ran successfully (findings allowed) without `--strict`.
- `1`: `--strict` was passed and at least one finding was emitted.
- `2`: usage/configuration error (missing/extra paths, unknown flag, missing base URL/model, invalid timeout).
- `3`: prerequisite/input/provider error (V1.3, V2.4, V2.7); takes precedence over `--strict` exit `1`.
- Help and version requests exit `0`.

### V8 — Review CLI and output

- V8.1 Command: `skillvet review <path>`; flags: `--strict`, `--base-url`, `--model`, `--api-key-file`, `--llm-config`, `--timeout`, `--no-cache` (review-local), `--json`, `-q/--quiet`, `--no-color`, `-h/--help`. Local flags and the path are order-independent after the `review` subcommand; persistent flags work before/after the subcommand.
- V8.2 Human output:
  - no findings: `review: ok`;
  - one finding: `review: 1 finding`;
  - multiple findings: `review: N findings`;
  - each finding: `  <severity> [<rubric_id>] (<confidence>): <suggestion> (<evidence>)`.
- V8.3 `--json` writes exactly one JSON object plus newline to stdout:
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
  `results` and `findings` are always arrays (`[]` when empty). No human output or ANSI in JSON. With `-q`, JSON is still printed.
- V8.4 `-q/--quiet` suppresses human-readable stdout output; exit codes and stderr errors remain.
- V8.5 Color applies only to human review labels (`ok`, severity labels) under the same color-enable rules as R14.5; JSON/help/version are never colored.
- V8.6 Help/version never call the provider. `skillvet help review`, `skillvet review --help`, and `-h` show review help including usage, examples, flags (`--strict`, `--base-url`, `--model`, `--api-key-file`, `--llm-config`, `--timeout`, `--no-cache`, `--json`, `-q/--quiet`, `--no-color`, `-h/--help`), env vars (including `SKILLVET_LLM_CONFIG`/`SKILLVET_LLM_TIMEOUT`), exit codes, and support URL.
- V8.7 Root help/concise help list the `review` command. Missing/extra review paths print an error and concise review usage to stderr, stdout empty, exit `2`. Unknown commands/flags follow R13 behavior.

### E1 — Inputs and prerequisites

- E1.1 `eval` accepts exactly one positional skill directory path. Missing or extra arguments are usage errors (exit `2`).
- E1.2 The path must exist, be a directory, contain a readable `SKILL.md`, and have parseable frontmatter framing/YAML mapping (same parser as `validate`/`review`). Field-level validation errors do not block eval.
- E1.3 Eval manifest path: `<skillDir>/evals/evals.json` by default. `--evals <file>` overrides it; a relative `--evals` path is resolved relative to the process working directory.
- E1.4 The manifest must exist, be a readable regular file, and contain valid UTF-8 JSON. Manifest parse/schema errors abort before any provider call, print `error: <message>` to stderr, and exit `3` (precedence over case failures). With `--json`, stdout is `{"results":[]}` plus newline; human stdout is empty.
- E1.5 Input files referenced by a case are resolved relative to the manifest file's directory and validated per case at execution time; an input-file error is recorded on that case and remaining cases continue.

### E2 — Eval manifest schema

- E2.1 Top-level JSON must be an object with a required, non-empty `cases` array. Unknown top-level fields are errors. Each case must be an object.
- E2.2 Case fields:
  - `id`: required non-empty string (not whitespace-only); must be unique within the manifest (exact string comparison). Preserve order.
  - `prompt`: required non-empty string (not whitespace-only).
  - `expected_output`: optional; if present must be a non-empty string (not whitespace-only).
  - `assertions`: optional array of objects with `type` in `contains`, `not_contains`, `regex`, `exact` and non-empty string `value`. `regex` values must compile with Go's regexp syntax. Unknown assertion fields are errors.
  - `input_files`: optional array of non-empty relative path strings.
  - `verify`: optional non-empty array of non-empty argv strings (see X1). Unknown case fields are errors.
  - At least one grading criterion is required: non-empty `assertions` or present `expected_output`.
- E2.3 Assertion and input-file arrays preserve manifest order. Cases execute sequentially in manifest order.
- E2.4 Schema errors identify the case index/id and field where applicable.

### E3 — Eval inputs, prompt, and execution bundle

- E3.1 Each input file path must be relative (not absolute), must not escape the manifest directory lexically after cleaning (`..` or `../...`), and must exist as a readable regular file. Missing, unreadable, directory, escaping, or absolute input-file paths are case errors.
- E3.2 Input files must be text: valid UTF-8 with no NUL byte. Non-text input files are case errors.
- E3.3 Input files are included in manifest order with per-file cap 65,536 bytes and total cap 262,144 bytes per case; truncate on a UTF-8 rune boundary. `truncated` is true when any bytes of the file were omitted (per-file or total cap).
- E3.4 The execution system message contains instructions to complete the user's task using the provided skill bundle and return only the final answer, followed by the review bundle JSON from V3.1–V3.4 built from the skill root, except that the resolved eval manifest file and all resolved case input files are excluded from the bundle manifest and content (so expected outputs, assertions, and input files are not exposed as skill content).
- E3.5 The execution user message is compact JSON `{"prompt":"...","input_files":[{"path":"...","content":"...","truncated":false}]}`. `input_files` is always an array (`[]` when none), paths are slash-normalized manifest-relative paths, and the message contains no expected_output, assertions, judge configuration, or absolute paths.
- E3.6 No skill script is executed; only the text bundle is sent to the model.

### E4 — Provider configuration, execution, and judge requests

- E4.1 Provider is an OpenAI-compatible HTTP chat completions endpoint with the same base URL/API-key/timeout behavior as V2.2–V2.6, plus:
  - `--judge-model` (env `SKILLVET_LLM_JUDGE_MODEL`) overrides the model used for judging; if neither is set, the execution model is used.
  - `--evals <file>` overrides the manifest path.
  - There is no `--strict` and no caching flag.
- E4.2 Flag/env/config precedence follows LC10; API key file content (trimmed) overrides `SKILLVET_LLM_API_KEY`; if no key is configured, no `Authorization` header is sent. Missing base URL or model is a configuration error (stderr, stdout empty, exit `2`). Unreadable `--api-key-file` is an input error (stderr, exit `3`; with `--json`, `{"results":[]}`). Invalid or non-positive `--timeout` is a usage error (exit `2`).
- E4.3 Each execution request is `POST` to the normalized `/chat/completions` endpoint with JSON `{"model":"<execution model>","temperature":0,"messages":[{"role":"system","content":"..."},{"role":"user","content":"..."}]}`, `Content-Type: application/json`, and optional `Authorization: Bearer <key>`.
- E4.4 Execution provider failures (network error, timeout, non-2xx status, invalid JSON envelope, missing/empty `choices[0].message.content`) are case errors; remaining cases continue.
- E4.5 When a case has `expected_output` and execution succeeded, run the LLM judge using the judge model (E4.1) and the same endpoint/key/timeout. Judge system prompt instructs the model to compare the actual output to the expected output for the prompt and return only strict JSON `{"passed": true|false, "reason": "...", "evidence": "..."}` with no markdown fences. Judge user message is compact JSON `{"prompt":"...","expected_output":"...","actual_output":"..."}`.
- E4.6 Judge response must be a JSON object with required boolean `passed`, non-empty string `reason`, and non-empty string `evidence`; unknown extra fields are ignored. Invalid JSON/schema is a case error.
- E4.7 Eval never reads or writes a cache; every invocation calls the provider for each executed request.
- E4.8 Provider response `usage` fields (`prompt_tokens`, `completion_tokens`, `total_tokens`) are captured when present; missing or non-numeric usage defaults to zero without failing eval.

### E5 — Grading and case errors

- E5.1 Deterministic assertions are evaluated in manifest order against the raw execution output:
  - `contains`: substring present;
  - `not_contains`: substring absent;
  - `regex`: Go regexp matches;
  - `exact`: byte-for-byte equality.
  All assertions must pass.
- E5.2 The judge runs whenever `expected_output` is present and execution succeeded, even if deterministic assertions failed. A case passes iff all deterministic assertions pass and (when run) `judge.passed` is true.
- E5.3 Case error behavior:
  - input-file error: no provider calls for that case; `passed: false`, `output: ""`, `assertions: []`, `judge: null`, non-empty `error`;
  - execution error: no judge; `passed: false`, `output: ""`, `assertions: []`, `judge: null`, non-empty `error`;
  - judge error: preserve `output` and evaluated `assertions`; `passed: false`, `judge: null`, non-empty `error`.
- E5.4 All cases are attempted after case errors; cases run in manifest order.
- E5.5 Each case result records `duration_ms` (non-negative integer milliseconds for case processing, including input loading, bundle preparation, provider calls, and grading) and `usage` (sum of `prompt_tokens`, `completion_tokens`, and `total_tokens` across the case's execution and judge calls; zeros when the provider omits usage). Human output is unchanged.

### E6 — Eval exit codes

- `0`: eval ran and every case passed.
- `1`: eval ran with no case errors and at least one case failed an assertion or judge.
- `2`: usage/configuration error (missing/extra paths, unknown flag, missing base URL/model, invalid timeout).
- `3`: prerequisite/input/provider error (skill prerequisite failure, manifest missing/unreadable/invalid, unreadable API key file, or any case error); takes precedence over exit `1`.
- Help and version requests exit `0`.

### E7 — Eval JSON output

- E7.1 `--json` writes exactly one JSON object plus newline:
  ```json
  {
    "results": [
      {
        "path": "my-skill",
        "cases": [
          {
            "id": "basic",
            "passed": true,
            "output": "the model response",
            "assertions": [
              {"type": "contains", "value": "foo", "passed": true}
            ],
            "judge": {
              "passed": true,
              "reason": "matches expected output",
              "evidence": "output contains the expected value"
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
- E7.2 `results`, `cases`, and `assertions` are always arrays (`[]` when empty). `judge` is an object or `null`. `error` is always a string (`""` on success; non-empty on case error). `duration_ms` and `usage` are always present on case results; `usage` always has `prompt_tokens`, `completion_tokens`, and `total_tokens` integers.
- E7.5 Default single-run output (`--runs 1`, no `--paired`) keeps the exact E7.1 case schema with no `runs`, `pass_rate`, `paired`, `summary`, or `assertion_hygiene` fields. Extended modes (`--runs > 1` or `--paired`) add: `pass_rate` and `runs` on each case; `paired` on each case when paired; top-level `summary` and `assertion_hygiene` (arrays always present). See E9–E11.
- E7.3 Pre-case exit-3 errors (skill prerequisite, manifest, unreadable API key file) print `{"results":[]}` with `--json`; exit-2 usage/config errors print nothing to stdout. No ANSI in JSON; `-q` does not suppress JSON.
- E7.4 Result ordering and fields other than `duration_ms` are deterministic for identical provider responses and manifest order; no timestamps. `duration_ms` is measured wall-clock time and may vary between runs.

### E8 — Eval human output, color, help, and CLI

- E8.1 Human output:
  - all cases pass: header `eval: ok`;
  - otherwise: header `eval: <passed>/<total> cases passed`;
  - one line per case in manifest order:
    - pass: `  pass <id>`;
    - fail: `  fail <id>: <reason>`;
    - error: `  error <id>: <error>`;
  - `<reason>` joins failed assertion descriptions `assertion <type> failed: <value>` and, when the judge failed, `judge failed: <reason>` with `; `.
- E8.2 `-q/--quiet` suppresses human-readable stdout; exit codes and stderr errors remain.
- E8.3 Color applies only to human labels (`ok`, `pass` green; `fail`, `error` red) under the same color-enable rules as R14.5; JSON/help/version are never colored.
- E8.4 Help/version never call the provider. `skillvet help eval`, `skillvet eval --help`, and `-h` show eval help including usage, examples, flags (`--evals`, `--base-url`, `--model`, `--judge-model`, `--api-key-file`, `--llm-config`, `--timeout`, `--runs`, `--pass-threshold`, `--paired`, `--json`, `-q/--quiet`, `--no-color`, `-h/--help`), env vars (including `SKILLVET_LLM_CONFIG`/`SKILLVET_LLM_TIMEOUT`), exit codes, and support URL.
- E8.5 Root help/concise help list the `eval` command. Missing/extra eval paths print an error and concise eval usage to stderr, stdout empty, exit `2`. Unknown commands/flags follow R13 behavior. Eval-local flags and the path are order-independent after the `eval` subcommand; persistent flags work before/after the subcommand; `--` terminates flag parsing.
- E8.6 `validate`, `lint`, `audit`, and `review` output and exit contracts remain unchanged.
- E8.7 Default single-run human output (E8.1) is unchanged. Extended human output (`--runs > 1` or `--paired`):
  - same header as E8.1 (`eval: ok` or `eval: <passed>/<total> cases passed`);
  - non-paired runs: `  pass <id> (<passed>/<total> runs)` or `  fail <id> (<passed>/<total> runs): <reason>`; `  error <id>: <error>`;
  - paired: `  pass <id> (with <w>/<N>, without <wo>/<N>)` or `  fail <id> (with <w>/<N>, without <wo>/<N>[, regression]): <reason>`; `  error <id>: <error>`; `<reason>` comes from the first failing with-skill run;
  - after case lines, when the manifest has at least one assertion, one line: `assertion hygiene: <always_pass> always_pass, <always_fail> always_fail, <mixed> mixed, <unverifiable> unverifiable`;
  - color applies only to labels (`ok`, `pass` green; `fail`, `error` red) as in E8.3; JSON/help/version never colored.


### E9 — Repeat trials

- E9.1 `eval` accepts `--runs N` (default `1`) and `--pass-threshold T` (default `1.0`). `N` must be an integer `>= 1`; `T` must satisfy `0 < T <= 1`. Invalid values are usage errors (stderr, stdout empty, exit `2`). Flags are order-independent after `eval`; persistent flags work before/after the subcommand.
- E9.2 Each case is executed `N` times sequentially in run order `0..N-1`. Input files and the skill bundle are prepared once per case; a case-level input/bundle error aborts that case before runs.
- E9.3 Each run performs execution (and judge when `expected_output` is present) using the same case prompt/input files and records: `passed`, `output`, `assertions` (in manifest order), `judge` (object or `null`), `error`, `duration_ms`, and `usage`. A run passes iff all assertions pass and (when run) the judge passes. Run error handling follows E5.3.
- E9.4 A case's `pass_rate` is `passed_runs / N` (0 when no runs executed). A case passes iff it has no case-level error, `N` runs executed, and `pass_rate >= T`. With the default `T = 1.0`, every run must pass.
- E9.5 If any run has an error, the case `error` is the first non-empty run error, the case does not pass, and the run continues remaining runs/cases; overall exit is `3` (precedence over `1`). Case-level input/bundle error produces `runs: []`, `pass_rate: 0`, `passed: false`, and non-empty `error`.
- E9.6 For runs `N > 1` (or extended output), the case keeps existing aggregate fields: `output`, `assertions`, and `judge` are taken from the last run; `error` is the first non-empty run error; `duration_ms` and `usage` are summed across runs (case prep included in `duration_ms`); `runs` is the per-run array in run order.
- E9.7 Exit codes remain E6 with threshold-based case pass: `0` all cases pass; `1` at least one case fails threshold and no errors; `2` usage/config error; `3` any case/run error.
- E9.8 Extended JSON `summary` contains: `total_cases`, `passed_cases`, `failed_cases`, `error_cases`, `total_runs`, `passed_runs`, `failed_runs`, `error_runs`, `pass_rate` (`passed_runs / total_runs`, 0 if none), `duration_ms`, `usage`; when paired, a `paired` object contains `with_skill` and `without_skill` side summaries (`runs`, `passed_runs`, `failed_runs`, `error_runs`, `pass_rate`, `duration_ms`, `usage`), `delta` (with rate minus without rate), `regressions`, and `gains`. `error_cases` counts cases with non-empty `error`; `failed_cases` counts non-error cases that did not pass; `failed_runs` counts non-error runs that did not pass.

### E10 — Paired evaluation

- E10.1 `eval --paired` runs each case in two configurations: **with skill** (normal E3 bundle system message) and **without skill** (no skill bundle). Without-skill execution uses the same user message, model, input files, assertions, judge, and timeout, with system message: `You are an AI agent completing a task. Answer the user's request. Return only the final answer.`
- E10.2 Execution order per case: for each run index `0..N-1`, execute with-skill then without-skill (each side runs execution and judge as applicable). Both sides use `--runs N` and `--pass-threshold T`.
- E10.3 Top-level case fields represent the with-skill side (`passed`, `pass_rate`, `output`, `assertions`, `judge`, `error`, `duration_ms`, `usage`, `runs`). A `paired` object is added with:
  - `without_skill`: side result with `passed`, `pass_rate`, `output`, `assertions`, `judge`, `error`, `duration_ms`, `usage`, `runs`;
  - `delta`: `with_skill.pass_rate - without_skill.pass_rate`;
  - `regression`: true iff without-skill side passes and with-skill side fails;
  - `gain`: true iff with-skill side passes and without-skill side fails.
- E10.4 A paired case's overall `passed` is true iff the with-skill side passes and `regression` is false. Case `error` is the first non-empty error from either side (or case-level input/bundle error); any side/run error sets case `error` and causes exit `3` (precedence over `1`).
- E10.5 Paired exit codes: `0` all paired cases pass with no regressions/errors; `1` at least one case fails or regresses and no errors; `2` usage/config error; `3` any case/run error.
- E10.6 `--paired` with `--runs N` runs each side `N` times; per-side `pass_rate` and `passed` use E9.4 threshold semantics. `--paired` with default runs `1` is an extended mode for output purposes (E7.5/E8.7).

### E11 — Assertion hygiene

- E11.1 When extended output is enabled (`--runs > 1` or `--paired`), eval reports assertion hygiene across all evaluated runs/configurations for each manifest assertion, in manifest case order then assertion order.
- E11.2 Each entry has `case_id`, `index` (0-based assertion index), `type`, `value`, `passed` count, `failed` count, `errors` count, and `status`.
- E11.3 Counts: for each run in with-skill and (when paired) without-skill configurations, if the assertion result at `index` exists, increment `passed` or `failed`; if the run errored before evaluating that assertion (or no runs executed), increment `errors` for the run/attempt when a run exists; no runs yields zero counts.
- E11.4 Status: `unverifiable` if `passed == 0 && failed == 0`; else `always_pass` if `passed > 0 && failed == 0 && errors == 0`; else `always_fail` if `failed > 0 && passed == 0 && errors == 0`; else `mixed`.
- E11.5 Extended JSON includes top-level `assertion_hygiene` (array, `[]` when no assertions) and `summary` (object). Extended human output includes the E8.7 hygiene summary line when assertions exist. Default single-run output omits both.


## Trigger evaluation layer (`skillvet trigger`)

`skillvet trigger` is a separate command that measures whether a model activates a skill from its metadata (`name` + `description`) for labeled queries. It does not read the skill body, references, or scripts and does not call `eval`.

### T1 — Inputs and manifest

- T1.1 `skillvet trigger <path>` accepts exactly one skill directory path. Missing/extra arguments are usage errors (exit `2`).
- T1.2 The path must exist, be a directory, contain a readable `SKILL.md`, and have parseable frontmatter framing/YAML mapping (same parser as `validate`). Field-level validation errors do not block trigger evaluation; `name` and `description` string values are used when present, otherwise empty strings.
- T1.3 Trigger manifest path: `<skillDir>/evals/triggers.json` by default. `--evals <file>` overrides it; a relative override resolves against the process working directory.
- T1.4 Manifest must be a readable regular UTF-8 JSON file. Parse/schema errors abort before any provider call, print `error: <message>` to stderr, and exit `3` (precedence over case failures). With `--json`, stdout is `{"results":[]}` plus newline; human stdout is empty.
- T1.5 Manifest schema: top-level object with required non-empty `cases` array; unknown top-level/case fields are errors. Each case has:
  - `id`: required non-empty string (not whitespace-only), unique within the manifest;
  - `query`: required non-empty string;
  - `should_trigger`: required boolean (`true`/`false`; missing/null/non-bool is an error);
  - `split`: optional string, exactly `train` or `validation`.
- T1.6 Cases preserve manifest order and execute sequentially.

### T2 — Provider request and response

- T2.1 Provider configuration matches eval (LC8–LC10): `--base-url`, `--model`, `--api-key-file`, `--llm-config`, `--timeout` and env/config fallbacks (`SKILLVET_LLM_BASE_URL`, `SKILLVET_LLM_MODEL`, `SKILLVET_LLM_API_KEY`, `SKILLVET_LLM_CONFIG`, `SKILLVET_LLM_TIMEOUT`). There is no `--judge-model`, no `--paired`, no cache, and no network unless configured. Flags override env and config; secrets are never flags/config.
- T2.2 `--runs N` (default `1`, integer `>= 1`) and `--pass-threshold T` (default `0.5`, `0 < T <= 1`) apply to trigger evaluation. Invalid values are usage errors (stderr, stdout empty, exit `2`).
- T2.3 Each case runs `N` times sequentially. Each run sends a `POST` to the normalized `/chat/completions` endpoint with `temperature: 0`, optional bearer auth, and two messages:
  - system: instruct the model to decide whether the provided skill should be used for the query using only the name and description, and return only strict JSON `{"trigger":true|false,"reason":"..."}` with no markdown fences;
  - user: compact JSON `{"name":"...","description":"...","query":"..."}`. The request must not include the skill body, references, scripts, or absolute paths.
- T2.4 Response content must be strict JSON object with required boolean `trigger` and non-empty string `reason`; unknown extra fields are ignored. Invalid JSON/schema/provider failure (network, timeout, non-2xx, bad envelope, empty content) is a run error.
- T2.5 A case's `trigger_rate` is triggered runs divided by `N` (0 when no runs executed).

### T3 — Scoring, errors, and exit codes

- T3.1 A case passes iff it has no error, `N` runs executed, and:
  - `should_trigger: true`: `trigger_rate >= T`;
  - `should_trigger: false`: `trigger_rate < T`.
- T3.2 Any run error makes the case fail with `error` equal to the first non-empty run error; remaining runs/cases continue. Overall exit `3` takes precedence over `1`.
- T3.3 Exit codes: `0` all cases pass, `1` at least one case fails with no errors, `2` usage/configuration error, `3` prerequisite/input/provider/schema error; help/version exit `0`.

### T4 — Trigger output

- T4.1 `--json` writes one JSON object plus newline:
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
              {
                "triggered": true,
                "reason": "matches PDF extraction",
                "error": "",
                "duration_ms": 12,
                "usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}
              }
            ]
          }
        ],
        "summary": {
          "total_cases": 1,
          "passed_cases": 1,
          "failed_cases": 0,
          "error_cases": 0,
          "total_runs": 1,
          "triggered_runs": 1,
          "error_runs": 0,
          "positive_cases": 1,
          "positive_passed": 1,
          "positive_trigger_rate": 1.0,
          "negative_cases": 0,
          "negative_passed": 0,
          "negative_trigger_rate": 0.0,
          "splits": [
            {"split": "train", "cases": 1, "passed": 1, "runs": 1, "triggered_runs": 1, "trigger_rate": 1.0}
          ]
        }
      }
    ]
  }
  ```
  `results`, `cases`, `runs`, and `splits` are always arrays (`[]` when empty). `split` is `""` when absent. `splits` includes only splits with at least one case in order `train`, `validation`, `unsplit` (unsplit cases have `split: ""`). Positive/negative trigger rates are triggered runs over total runs in that group (0 when no runs); `triggered_runs` counts triggered runs across all cases.
- T4.2 Human output:
  - all pass: `trigger: ok`; otherwise `trigger: <passed>/<total> cases passed`;
  - per case in manifest order: `  pass <id> (<triggered>/<runs> triggered, <positive|negative>[, <split>])`, `  fail <id> (<triggered>/<runs> triggered, <positive|negative>[, <split>])`, or `  error <id>: <error>`;
  - `-q`/`--quiet` suppresses human stdout; color applies only to labels (`ok`/`pass` green; `fail`/`error` red); JSON/help/version never colored.
- T4.3 Help/version never call the provider. `trigger --help`, `trigger -h`, and `help trigger` include usage, examples, flags (`--evals`, `--base-url`, `--model`, `--api-key-file`, `--llm-config`, `--timeout`, `--runs`, `--pass-threshold`, `--json`, `-q/--quiet`, `--no-color`, `-h/--help`), env vars (including `SKILLVET_LLM_CONFIG`/`SKILLVET_LLM_TIMEOUT`), exit codes, and support URL. Root/concise help list `trigger`; local flags and path are order-independent after `trigger`; `--` terminates flag parsing.

## Optional verification scripts (eval extension)

### X1 — Manifest and opt-in

- X1.1 Eval manifest cases may include optional `verify`: a non-empty array of non-empty strings representing an argv command. `null`, strings, empty arrays, and non-string/empty elements are schema errors. Unknown fields remain errors.
- X1.2 `eval` accepts `--allow-verify-scripts` (local boolean, default `false`). If any case has `verify` and the flag is absent, eval aborts before any provider call with a stderr configuration error, stdout empty, and exit `2`. Help lists the flag; flags remain order-independent after `eval`.
- X1.3 Without `verify` fields, eval behavior/output is unchanged and no process is executed.

### X2 — Verification execution and results

- X2.1 When allowed and configured, each run executes the case's `verify` argv after successful model execution and before the judge, without a shell (`exec.CommandContext` on argv), with working directory equal to the skill root, stdin equal to the raw model output, inherited environment plus `SKILLVET_CASE_ID=<case id>`, and timeout equal to `--timeout`.
- X2.2 Stdout and stderr are captured up to 65,536 bytes each (UTF-8 rune-boundary truncation). Exit code `0` is a verification pass; any non-zero exit is a verification failure (not a run error) with `exit_code` set. Command start failure or timeout is a run error with `verify.error` non-empty and exit `3` precedence.
- X2.3 Each run result may include `verify`:
  ```json
  {
    "command": ["bash", "scripts/check.sh"],
    "passed": true,
    "exit_code": 0,
    "stdout": "...",
    "stderr": "...",
    "error": ""
  }
  ```
  The field is present when verification ran; it is omitted when not configured or when execution failed before verification. Case-level `verify` is the last run's verification result when present (omit when none).
- X2.4 A run passes iff all assertions pass, verification passes when configured/run, and (when run) the judge passes. Failure reason includes `verify failed: exit code <N>` when verification exits non-zero. Verification runs for every repeat trial and both paired sides; assertion hygiene is unchanged.

## Skill-version comparison layer (`skillvet compare`)

`skillvet compare` runs eval cases against two skill directories and uses a blind LLM judge to compare anonymous outputs without revealing which version produced which output.

### M1 — Inputs and manifest

- M1.1 `skillvet compare <current> <baseline>` accepts exactly two positional skill directory paths. Missing/extra arguments are usage errors (exit `2`).
- M1.2 Both paths must exist, be directories, contain readable `SKILL.md`, and have parseable frontmatter framing/YAML mapping; field-level validation errors do not block comparison.
- M1.3 Eval manifest path defaults to `<current>/evals/evals.json`; `--evals <file>` overrides it (relative to cwd). Manifest schema, input-file resolution/caps, and parse/schema error behavior are the same as E1/E2/E3. `verify` fields are not executed by `compare`.
- M1.4 Compare is opt-in network-only like eval and never reads/writes a cache.

### M2 — Provider configuration and flags

- M2.1 Provider flags/env/config match eval (LC8–LC10) including `--judge-model` (env `SKILLVET_LLM_JUDGE_MODEL`, config `judgeModel`, default execution model), `--base-url`, `--model`, `--api-key-file`, `--llm-config`, `--timeout`, `--evals`, plus persistent `--json`, `-q/--quiet`, `--no-color`, `-h/--help`. Missing base URL/model exit `2`; unreadable API key file/config exit `3`; invalid timeout/config exit `2`.
- M2.2 Help/version never call the provider. Compare help includes flags/env vars/exit codes/support URL; root/concise help list `compare`; local flags and both paths are order-independent after `compare`; `--` terminates flag parsing.

### M3 — Execution and deterministic assertions

- M3.1 Per case, input files and the user message are prepared once. Execute the current skill first, then the baseline skill, each with its own review bundle system message, the same user message, model, and timeout. Each side records `output`, `assertions` (evaluated against raw output; empty array when none), `passed` (true iff no error and all assertions pass; vacuous true with no assertions), `duration_ms`, and `usage`.
- M3.2 Execution provider failure on either side is a case error (first non-empty error) and remaining cases continue; exit `3` takes precedence over other outcomes.

### M4 — Blind judge

- M4.1 After both sides execute successfully, run the blind judge using the judge model and same endpoint/key/timeout. Labels are deterministically anonymous by case index: even index (0-based) maps `A=current, B=baseline`; odd index maps `A=baseline, B=current`. The mapping is never sent to the judge.
- M4.2 Judge system prompt instructs comparison of two anonymous outputs without assuming which version is better and return only strict JSON `{"winner":"A"|"B"|"tie","reason":"...","evidence":"..."}` with non-empty reason/evidence and no markdown fences. Judge user message is compact JSON `{"prompt":"...","output_a":"...","output_b":"..."}` plus `expected_output` when the case declares it; it must not include skill names, skill paths, or the words current/baseline as version labels.
- M4.3 Judge response must be a JSON object with `winner` in `A|B|tie`, non-empty `reason`, and non-empty `evidence`; unknown extra fields are ignored. Invalid JSON/schema/provider failure is a case error.
- M4.4 Map `A`/`B` back to `current`/`baseline` using M4.1; `tie` stays `tie`.

### M5 — Output and exit codes

- M5.1 `--json` writes one JSON object plus newline:
  ```json
  {
    "current": "current-path",
    "baseline": "baseline-path",
    "cases": [
      {
        "id": "case",
        "current": {
          "passed": true,
          "output": "...",
          "assertions": [{"type": "contains", "value": "ok", "passed": true}],
          "duration_ms": 10,
          "usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}
        },
        "baseline": {
          "passed": false,
          "output": "...",
          "assertions": [{"type": "contains", "value": "ok", "passed": false}],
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
  `cases`, side `assertions`, and arrays are always arrays; side `passed` is boolean; `winner` is `current`, `baseline`, `tie`, or `""` on error. Pre-case exit-3 errors print `{"current":"<path>","baseline":"<path>","cases":[],"summary":{"total_cases":0,"current_wins":0,"baseline_wins":0,"ties":0,"error_cases":0}}` with `--json`; exit-2 errors print nothing to stdout.
- M5.2 Human output:
  - header `compare: current <C>, baseline <B>, ties <T>` (append `, errors <E>` when E > 0);
  - per case in manifest order: `  current <id>: <reason>`, `  baseline <id>: <reason>`, `  tie <id>: <reason>`, or `  error <id>: <error>`;
  - `-q`/`--quiet` suppresses human stdout; color applies only to labels (`current`/`tie` green, `baseline` red, `error` red); JSON/help/version never colored.
- M5.3 Exit codes: `0` comparison ran with no case errors (regardless of wins/ties); `2` usage/config error; `3` prerequisite/input/provider/judge error (precedence over everything). Help/version exit `0`.


## Behavioral obligations

### Constraints
- `validate`, `lint`, and `audit` perform no network access and no filesystem writes; `review` performs opt-in network calls and best-effort cache writes; `eval` performs opt-in network calls and no filesystem writes.
- Never execute skill content, bundled scripts, or verification commands; read-only apart from the review cache.
- File-reference existence checks never stat paths outside the skill root (absolute and escaping targets are warned without stat).
- Only existing local Markdown files inside the skill root are read for nested reference traversal; non-Markdown targets are never parsed.
- ASCII-only skill names; exact directory-name match; no normalization.
- Corpus audit uses only deterministic lexical analysis of parsed names, metadata, and descriptions; no embeddings or LLM calls.
- `validate`, `lint`, `audit`, `review`, and `eval` are independent commands; later commands never alter earlier commands' output or exit codes.
- Hard spec requirements are errors; selected recommendations are warnings; warnings never fail validation.

### Invariants
- All supplied paths are validated; results preserve argument order.
- `valid == (len(errors) == 0 && !ioFailure)`; overall `valid` is the conjunction of result validity.
- Exit code precedence: usage `2` (before validation) > I/O `3` > validation `1` > valid `0`.
- Finding codes are stable identifiers; messages are human-readable.
- Output contains no timestamps and is deterministic for identical input/environment and provider responses.
- Eval case results preserve manifest order; every case is attempted unless a pre-case prerequisite/manifest/config error aborts the run.
- Eval default single-run output and human format remain unchanged; extended output is opt-in via `--runs > 1` or `--paired`.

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
- Must not treat audit findings as failures without `--strict`.
- Must not recursively discover skills in `audit`; each positional path is one skill directory.
- Must not use embeddings/LLM/network for description similarity or trigger extraction.
- Must not expose the eval manifest, expected outputs, assertions, or input files as skill bundle content to the execution model.
- Must not call the judge when `expected_output` is absent or execution failed.
- Must not cache eval responses or skip provider calls on repeat invocation.
- Must not execute skill scripts or verification commands during eval.
- Must not accept absolute or escaping input-file paths in eval manifests.
- Must not stop remaining eval cases after a case-level input/provider error; exit `3` must take precedence over case failures.
- Must not change default eval single-run JSON/human output when new flags are absent.
- Must not send the skill bundle in without-skill paired runs.
- Must not treat regressions as passes in paired mode.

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
- Eval manifest schema boundaries: empty `cases`, duplicate/whitespace-only IDs, missing/empty prompt, empty expected_output, unknown fields, empty assertion value, invalid regex, empty assertions with no expected_output, absolute/escaping/missing/non-text input files.
- Eval input-file caps at 65,536 bytes/file and 262,144 bytes total per case with UTF-8 rune-boundary truncation.
- Eval judge runs when expected_output exists even if assertions fail; judge passes/fails with strict JSON; judge schema failure is a case error.
- Eval pre-case input error with `--json` prints `{"results":[]}`; config error exits `2` with empty stdout.
- Eval `--runs 0`/negative, non-integer runs, `--pass-threshold <= 0`, `> 1`, or non-numeric are usage errors (exit `2`).
- Paired threshold edge: with pass rate below threshold and without at/above threshold is a regression; both below is a failure but not a regression; both at/above is a pass.

### Tie-breaking rules
- Unknown fields sorted lexicographically; metadata violations sorted by rendered key; reference warnings in depth-first document order with dedupe by `(code, source, target)`; referenced-file size warnings before that file's reference warnings; errors before warnings in human output; results in argument order.
- Eval results preserve manifest case order and input-file order; assertion failures and judge reasons are reported in that order; JSON cases/assertions are always arrays; exit precedence is `2` > `3` > `1` > `0`.

### Exception and error handling
- Missing path / non-directory / unreadable `SKILL.md` are reported per-path findings with `valid: false` and I/O failure status; they do not abort other paths.
- Usage errors print to stderr with a corrective hint where possible and exit `2`.
- If both I/O and validation failures occur, exit `3`.
- Unexpected internal errors produce a short stderr message and exit `2`.
- Eval manifest parse/schema failures abort before provider calls with exit `3`; per-case input/provider/judge errors are recorded on the case, remaining cases continue, and the overall exit is `3` (precedence over case failures `1`).
- Eval config errors (missing base URL/model, invalid timeout) print to stderr, print nothing to stdout even with `--json`, and exit `2`.

## Non-functional requirements

- **Performance:** validation is linear in `SKILL.md` size plus total traversed referenced Markdown size; each referenced Markdown file is parsed at most once; typical skill validates well under 100 ms; no network for validate/lint/audit. Eval performs one execution request per case plus one judge request per case with expected_output, sequentially, with no caching.
- **Security:** never execute or source skill content/scripts; no shell invocation; reference/script stat/read confined to the skill root; eval input-file reads are lexically confined to the manifest directory; eval execution bundle excludes the manifest and input files; API keys come from env or a key file, never flags; no secrets/env beyond provider/color variables.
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
| AC23 | L1, L7 | Lint prerequisites: parseable skill lints even with field errors; missing/unparseable path prints stderr error, omits result, exits 3; usage errors exit 2; multiple paths continue. |
| AC24 | L2, L8 | Lint finding schema includes code/message/confidence/evidence; human and JSON formats exact; findings arrays; deterministic order; dedupe. |
| AC25 | L3 | Description heuristics: too-short boundary 39/40, missing-when cue detection, non-imperative prefix detection, evidence truncation, skipped when description absent/empty. |
| AC26 | L4 | Body heuristics: body-empty short-circuit; headings, steps, examples, edge cases missing/present cases. |
| AC27 | L5 | Script heuristics: executable bit, shebang, shell error handling, usage; sorted files; known extensions; non-shell skip for L5.3; unreadable/missing scripts dir behavior. |
| AC28 | L6 | Reference focus: referenced Markdown files with/without headings, >8 top-level sections boundary, nested traversal, non-Markdown skipped, cycles/diamonds safe. |
| AC29 | L7, L8 | Lint CLI: `--strict` exit 1 on findings, default exit 0, input failure exit 3 precedence; help content; flags order-independent after lint; quiet/color/JSON behavior; validate unchanged. |
| AC30 | C1, C2 | Audit prerequisites, path dedupe, field-error tolerance, deterministic finding ordering/schema, multi-path continuation. |
| AC31 | C3 | Duplicate name grouping, exact match, confidence/evidence/skills, missing/non-string/empty name skipped. |
| AC32 | C4 | Metadata conflict detection across skills, identical values ignored, non-string entries skipped, sorted values/skills. |
| AC33 | C5 | Description tokenization/stopwords, duplicate detection, Jaccard 0.6 boundary, minimum 3 tokens, labels/ordering. |
| AC34 | C6 | Trigger phrase extraction markers/sentence bounds/min 2 tokens, shared phrase grouping/sorting. |
| AC35 | C7, C8 | Audit CLI: advisory default 0, `--strict` 1, usage 2, input failure 3 precedence; human/JSON output exact; help; flags order-independent; quiet/color; validate/lint unchanged. |
| AC36 | V1 | Review prerequisites: one path, parseable skill, field errors tolerated, input/provider errors stderr + exit 3 precedence, no network on other commands. |
| AC37 | V2 | Provider config flags/env precedence, API key file/env/no header, endpoint normalization, request JSON shape/temperature/headers, timeout, config errors exit 2/3. |
| AC38 | V3 | Bundle manifest all files sorted with size/kind/included/truncated; content order SKILL.md/referenced MD/scripts; text detection; 64 KiB/file and 256 KiB total caps/rune boundary. |
| AC39 | V4, V5 | Prompt contains rubric IDs/schema; response validation accepts valid findings, rejects missing/invalid fields/unknown rubric; dedupe/sort; empty findings valid. |
| AC40 | V6 | Cache default dir/key, hit skips HTTP, corrupt treated miss, --no-cache disables, write errors ignored. |
| AC41 | V7, V8 | Review CLI: advisory 0, strict 1, usage/config 2, input/provider 3 precedence; human/JSON schema exact; quiet/color; help; flags order-independent; missing/extra args usage; validate/lint/audit unchanged. |

| AC42 | E1 | Eval prerequisites: one path, parseable skill, field errors tolerated; default `evals/evals.json` and `--evals` override; missing/unreadable/invalid manifest exits 3 with empty JSON results; no provider calls before manifest validation. |
| AC43 | E2 | Manifest schema: required non-empty `cases`, unique non-empty ids, required prompt, optional expected_output/assertions/input_files, unknown fields rejected, assertion types/regex validation, at least one grading criterion, manifest order preserved. |
| AC44 | E3 | Input files: relative resolution, absolute/escape rejection, missing/non-text errors, per-file/total caps and rune-boundary truncation; user JSON shape; system bundle excludes manifest/input files and absolute paths; no script execution. |
| AC45 | E4 | Provider config: flags/env precedence, judge-model fallback, API key file/env/no header, endpoint normalization, request shape/temperature/headers, timeout, missing base/model exit 2, unreadable key exit 3, no caching. |
| AC46 | E5 | Assertions: contains/not_contains/regex/exact boundaries, all must pass; judge runs only when expected_output exists and execution succeeded, even if assertions fail; judge request/payload/schema; case passes only when assertions and judge pass; case errors continue. |
| AC47 | E6 | Exit codes: 0 all pass, 1 any case fail without errors, 2 usage/config, 3 pre-case or case input/provider/judge error with precedence over 1; help/version 0. |
| AC48 | E7 | Eval JSON: `{results:[{path,cases:[{id,passed,output,assertions,judge,error}]}]}`, arrays, judge null/object, error string, empty results on pre-case exit-3 errors, no ANSI, one line newline, quiet unaffected. |
| AC49 | E8 | Eval human output: `eval: ok` / `eval: P/T cases passed` with pass/fail/error lines and reasons; quiet/color behavior; help/root/concise help content and usage errors. |
| AC50 | E8.6 | `validate`, `lint`, `audit`, and `review` outputs/exit contracts unchanged after eval implementation. |

| AC51 | L2, L4, L6 | Research-guided lint heuristics: `body-missing-grounding`, `body-missing-verification`, `body-missing-recovery`, `reference-missing-load-guidance`; low confidence, deterministic order/evidence, skipped on body-empty, no reference finding without traversed Markdown. |
| AC52 | V4, V6 | Review prompt version 2 includes all 11 rubric IDs in order (6 existing + 5 new), accepts new rubrics in responses, and invalidates v1 cache entries. |
| AC53 | E4, E5, E7 | Eval captures provider token usage and per-case `duration_ms`; JSON case results always include both; missing usage defaults to zeros; human output unchanged. |

| AC54 | E9 | Repeat trials: `--runs N` and `--pass-threshold T` validation, N sequential runs per case, per-case `pass_rate` and threshold pass rule, run-level results/aggregates, error precedence, exit codes. |
| AC55 | E10 | Paired eval: with-skill vs without-skill runs, no-skill system prompt, paired `without_skill` side, delta/gain/regression, paired pass/exit semantics, paired + runs. |
| AC56 | E11 | Assertion hygiene: counts across runs/configs, statuses always_pass/always_fail/mixed/unverifiable, manifest/assertion order, extended JSON/human output, default output unchanged. |

| AC57 | T1–T4 | Trigger command: separate `trigger` command with `evals/triggers.json`/`--evals`, strict case schema (`id`,`query`,`should_trigger`,`split`), metadata-only request, `--runs`/`--pass-threshold` (default 0.5), positive >= T / negative < T scoring, rates/splits/summary, JSON/human/help/exit contracts. |
| AC58 | X1–X2 | Optional verification scripts: manifest `verify` argv validation, `--allow-verify-scripts` opt-in (missing -> exit 2 before provider), no-shell execution with stdin output/cwd/env/timeout/capture, pass/fail/error semantics, result fields, runs/paired support, default output unchanged when absent. |
| AC59 | M1–M5 | Compare command: two skill dirs + eval manifest, current/baseline execution + assertions, deterministic anonymous A/B labels by case parity, blind judge schema/payload without version identity, mapped winners, summary, JSON/human/help/exit contracts. |

## Assumptions

See `clarification-log.md` assumptions A1–A114.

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
- **Lint finding:** An advisory heuristic result with `code`, `message`, `confidence` (`high|medium|low`), and `evidence`; never a validation error.
- **Confidence:** Heuristic strength: `high` for mechanically strong checks (e.g. executable bit), `medium` for pattern-based checks, `low` for weak heuristics.
- **Evidence:** Deterministic context string: quoted/truncated description, body marker, or skill-root-relative path.
- **Corpus audit:** Cross-skill checks over multiple skill directories (`skillvet audit`).
- **Audit finding:** An advisory corpus result with `code`, `message`, `confidence`, `evidence`, and `skills` (involved display paths).
- **Token set / Jaccard:** Lowercased non-stopword tokens; similarity `|intersection| / |union|`.
- **Trigger phrase:** Normalized text after a trigger marker (`when`, `whenever`, `use when`, `use for`, etc.) up to sentence punctuation.
- **Review finding:** LLM rubric result with `rubric_id`, `severity` (`warning|info`), `confidence`, `evidence`, and `suggestion`.
- **Review bundle:** Manifest plus capped UTF-8 content of `SKILL.md`, referenced Markdown, and script text files sent to the provider.
- **Review cache:** XDG cache of validated provider findings keyed by prompt version, model, normalized base URL, and bundle JSON.
- **Eval case:** One entry in the eval manifest with `id`, `prompt`, optional `expected_output`, `assertions`, and `input_files`.
- **Eval assertion:** Deterministic output check of type `contains`, `not_contains`, `regex`, or `exact` with a value.
- **Eval judge:** LLM call comparing actual output to `expected_output`, returning `{passed, reason, evidence}`.
- **Eval manifest:** JSON file (`evals/evals.json` by default) containing the `cases` array.
- **Eval input file:** Text file referenced by a case, resolved relative to the eval manifest directory and included in the user message.

## LLM request customization core (Phase 1 library capability)

### LC1 — Shared provider customization

All LLM operations (`review`, `eval`, `trigger`, `compare`) accept a provider-neutral customization value for custom request headers and request-body extensions. When the value is absent or empty, provider requests remain exactly as before.

### LC2 — Combined customization

The customization value contains:
- global custom headers;
- global request-body extensions;
- per-model overrides, each containing optional headers and request-body extensions.

### LC3 — Effective customization selection

The effective customization for a request is selected by exact equality between the model name actually sent and a per-model key. The execution model and judge model are selected independently. No wildcard, alias, provider-specific interpretation, or fallback matching occurs in Phase 1.

### LC4 — Merge semantics

- Effective headers are global headers merged with the selected model's headers; model values win.
- Effective request extensions are global extensions merged with the selected model's extensions; model values win.
- Object maps merge recursively. Arrays and scalars replace inherited values. `null` is an ordinary JSON value and never deletes an inherited field.
- Merging does not mutate the supplied customization value.

### LC5 — Request application

Custom headers are sent with each chat-completions request. Request extensions are merged into the request body without changing the existing required model, temperature, and messages. Reserved and sensitive fields are never silently ignored or overridden.

### LC6 — Validation

Before any provider call, the complete effective customization is validated:
- Reserved top-level request fields are exactly `model`, `messages`, `temperature`, and `stream`. Nested fields with those names are allowed.
- Sensitive header names are `Content-Type` and `Authorization`, compared case-insensitively.
- Custom header names and values must be non-empty, use HTTP token/value text without CR/LF, and must not contain case-insensitive duplicate keys within one customization layer.
- Invalid input produces a deterministic error naming the offending field and whether it came from the global or model layer. The operation aborts before any provider call; no partial request stream is sent.

### LC7 — Compatibility

Phase 1 adds no CLI flags, environment configuration, config files, help changes, output schema changes, cache-key changes, Pi import behavior, or provider-specific behavior. Existing non-LLM commands and all default LLM requests remain unchanged.

## Behavioral obligations — LLM request customization

### Constraints
- Customization applies only to chat-completions requests made through the shared LLM provider helper.
- Customization values are literal in Phase 1; no environment interpolation or command execution occurs.
- The review cache key and cache behavior remain unchanged in Phase 1.

### Invariants
- Required request fields remain present and controlled by `skillvet`.
- Execution and judge requests use their own exact-model effective customizations.
- Compare applies shared execution-model settings to both current and baseline sides.
- Validation completes before the first provider request.

### Negative requirements
- Must not allow custom fields to override `model`, `messages`, `temperature`, or `stream`.
- Must not allow custom `Content-Type` or `Authorization` headers.
- Must not mutate caller-provided customization values.
- Must not interpret wildcards, provider-specific routing rules, or environment references in Phase 1.
- Must not change CLI behavior, output schemas, exit codes, or non-LLM commands.
- Must not change review cache keys in Phase 1.

### Edge cases
- Absent/empty customization is valid and produces the existing request.
- A model override may affect only headers, only request extensions, or both.
- A model override with the same model as another call site is selected independently per request.
- Nested reserved field names (for example, an object under `provider` containing `model`) are allowed.
- Case-different custom header spellings are treated as the same name.
- Invalid global customization is rejected even when a model override would otherwise be valid.

### Tie-breaking rules
- Validation errors are deterministic and name the offending field and global/model layer.
- When both layers contain the same valid header or request field, the model layer wins.

### Exception and error handling
- Invalid customization is a pre-provider failure. Existing command error semantics remain available to the caller; Phase 1 adds no CLI exit-code contract.

## Non-functional requirements — LLM request customization

- **Performance:** validation and merge work are linear in customization size and performed once per operation before requests.
- **Security:** sensitive transport headers are rejected; no command execution or environment interpolation is performed; credentials are never added by customization.
- **Maintainability:** one shared provider-neutral implementation serves all LLM commands and avoids provider-specific branching.
- **Domain quality:** exact-model selection and deterministic merge semantics make request behavior auditable and reproducible.

## Acceptance criteria — LLM request customization

| ID | Requirement | Observable criterion / test idea |
|----|-------------|----------------------------------|
| AC60 | LC1–LC5 | Review, eval, trigger, and compare requests carry configured custom headers and request extensions; absent customization reproduces the exact existing request. |
| AC61 | LC2–LC4 | Global/model header and body merge tests cover nested objects, array/scalar replacement, null as ordinary value, model precedence, and no caller-state mutation. |
| AC62 | LC3, LC5 | Eval/compare execution calls use `Model` overrides and judge calls use `JudgeModel` overrides; compare sides share execution-model settings symmetrically. |
| AC63 | LC6 | Reserved request fields and sensitive/invalid headers abort before any provider call with deterministic field-naming errors. |
| AC64 | LC7 | No CLI behavior, output/exit, cache-key, non-LLM command, or default LLM request changes when customization is absent. |

## Glossary — LLM request customization

- **Customization:** Provider-neutral value containing global headers/body extensions and per-model overrides.
- **Effective customization:** Selected and merged headers/body extensions for one request model.
- **Request extension:** Additional JSON fields merged into the chat-completions request body.
- **Reserved request field:** Protocol-critical top-level body field controlled by `skillvet`.
- **Sensitive header:** Transport header that `skillvet` controls and rejects in customization.

## LLM configuration and cache isolation (Phase 2)

Phase 2 supersedes LC7's Phase 1-only exclusions of CLI configuration and cache-key changes; it preserves the other Phase 1 customization rules.

- **LC8 — Configuration source:** `review`, `eval`, `trigger`, and `compare` accept `--llm-config <file>`; absent the flag, use `SKILLVET_LLM_CONFIG` if nonempty. No other file is discovered. Paths are relative to the working directory. Invalid configuration exits 2 with empty stdout; unreadable/missing config exits 3 with the existing command-specific pre-case JSON shape when requested. Both fail before provider calls.
- **LC9 — JSON schema:** A UTF-8 JSON object accepts only optional `baseUrl`, `model`, `judgeModel`, `timeout` (nonempty strings, timeout a positive Go duration), `headers` (string map), `request` (object), and `models` (model-name map of objects with only `headers` and `request`). Reject duplicate keys, unknown structural fields, wrong types, structural nulls, reserved request fields and prohibited headers. Arbitrary valid JSON values, including null, are allowed within request objects; preserve JSON numbers. Reject API-key fields; credentials remain in `--api-key-file` or `SKILLVET_LLM_API_KEY`.
- **LC10 — Precedence:** For connection defaults, explicitly supplied flags win over nonempty corresponding environment variables, then file values, then defaults. `SKILLVET_LLM_TIMEOUT` is a positive Go duration; timeout defaults to 60s. Explicit invalid values do not silently fall back. `--api-key-file` still overrides `SKILLVET_LLM_API_KEY`. Judge model defaults to the effective execution model. All configured overrides are validated before network requests.
- **LC11 — Headers:** Expand `$NAME`, `${NAME}`, and `$$` in custom header values using the process environment; variable names use ASCII shell identifier syntax. Missing/empty references or malformed syntax are config errors. Expansion is nonrecursive and resulting values must satisfy existing HTTP header validation. No command is executed; `!command` is literal. Body values are not expanded. Model headers override global headers case-insensitively.
- **LC12 — Review cache:** Use a new versioned key incorporating existing prompt/model/normalized base URL/bundle inputs plus canonical effective custom headers (case-insensitive names) and request extensions. Exclude the API key. Equivalent effective settings yield cache hits; changed effective settings miss; unused model overrides do not alter a key. Never read legacy keys, including for no customization. `--no-cache` behavior remains unchanged.
- **LC13 — Security and compatibility:** Never log config/request bodies, header values, or credentials. Provider HTTP errors report the operation and status but omit the untrusted response body for every LLM command, even without config. `validate`, `lint`, and `audit` remain independent and do not load the config. Existing output schemas and exit contracts remain unchanged except the explicit error behavior above.

### Acceptance criteria

| ID | Requirement | Observable criterion |
|----|-------------|----------------------|
| AC65 | LC8–LC10 | Each LLM command loads config by flag or env, applies connection precedence and correct exit/error JSON behavior; invalid configurations cause zero calls. |
| AC66 | LC9–LC11 | Strict JSON schema, numeric preservation, reserved fields, expansion/escaping/missing variables, no command execution, exact-model overrides, and case-insensitive header precedence are verified. |
| AC67 | LC12 | Cache tests prove old-key misses, canonical equivalence hits, effective header/body changes miss, unused overrides do not affect keys, API-key changes do not affect keys, and no-cache bypasses. |
| AC68 | LC13 | A provider echoing secrets/request content in an HTTP error does not expose them; existing CLI and non-LLM tests remain green with updated expected HTTP error text. |

**Glossary:** Effective customization is the merged, interpolated headers and request extensions for the actual request model; structural fields are the config schema fields outside arbitrary request objects. Assumptions A98–A105 apply.

## Thinking level support (Phase 4; Pi integration skipped)

- **TL1 — Surface and precedence:** `review`, `eval`, `trigger`, and `compare` accept local `--thinking-level`; if absent, nonempty `SKILLVET_LLM_THINKING_LEVEL`; if absent, config `thinkingLevel`; otherwise no level. Flags override env/config. Invalid explicit values exit `2` with empty stdout; config-file I/O remains exit `3` with existing command-specific pre-case JSON shapes. No Pi file import/runtime or implicit thinking default is introduced.
- **TL2 — Levels and schema:** Allowed levels are exactly `off`, `minimal`, `low`, `medium`, `high`, `xhigh`, `max`. Config accepts optional top-level `thinkingLevel` (allowed level string), top-level `thinkingLevels` (map allowed level → request object), and optional `thinkingLevels` inside each `models` entry (same map). Unknown level keys, structural nulls, wrong types, duplicate JSON keys, and reserved request fields in overlays are config errors. All defined overlays are validated before provider calls, including unused models/levels.
- **TL3 — Request overlays:** Per-level maps contain only request extensions; headers and connection settings are unaffected. Effective request merge order is global base request → exact-model base request → global selected-level request → exact-model selected-level request, using existing object/array/scalar/null merge semantics. A selected level with no matching overlay leaves the base request unchanged; no selected level means no overlay is applied.
- **TL4 — Application:** The selected level applies to every LLM call: review; eval execution and judge; trigger; compare current/baseline sides and judge. Execution and judge model overrides use their own exact-model level overlays. Caller-provided customization values are not mutated.
- **TL5 — Cache and compatibility:** Review cache keys continue to hash the canonical effective request after thinking overlays; API keys remain excluded. With no selected level and no overlays, all existing requests, outputs, cache behavior, and exit contracts remain unchanged.

### Acceptance criteria

| ID | Requirement | Observable criterion |
|----|-------------|----------------------|
| AC69 | TL1 | All four commands accept `--thinking-level`, env `SKILLVET_LLM_THINKING_LEVEL`, and config `thinkingLevel` with flag > env > config > unset precedence; invalid values exit `2` before provider calls; no Pi files are read. |
| AC70 | TL2 | Strict config validation accepts the seven allowed levels and global/model `thinkingLevels` request maps, rejecting unknown levels, nulls, wrong types, and reserved request fields, including unused definitions. |
| AC71 | TL3–TL4 | Global/model/level overlay merge order is deterministic and non-mutating; selected overlays reach execution/judge/side requests for all four commands; unset/no-match behavior preserves base requests. |
| AC72 | TL5 | Review cache hits/misses follow the effective request after thinking overlays and continue excluding API keys; default behavior remains unchanged. |

**Glossary:** Thinking level is a selected lowercase level name; a thinking overlay is the selected level's request extension map at global or model scope. Assumptions A106–A114 apply.
