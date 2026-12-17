# Clarification Log

| ID | Type | Question | Answer | Resolution |
|----|------|----------|--------|------------|
| Q1 | Incompleteness | Does the draft intent brief match intent? | Confirmed as written. | Answered |
| Q2 | Ambiguity | Tool/binary name? | `skillcheck`. | Answered |
| Q3 | Ambiguity | How to treat spec recommendations? | Hard requirements = errors; recommendations = warnings. | Answered |
| Q4 | Ambiguity | CLI command shape? | `skillcheck validate <path>...` plus `version`/`help`; global flags `--json`, `--no-color`, `-q`, `--version`, `-h/--help`. | Answered |
| Q5 | Ambiguity | `name` character set (spec says "unicode lowercase alphanumeric (`a-z`, `0-9`)" while reference validator accepts Unicode)? | ASCII only: `a-z`, `0-9`, hyphen. | Answered |
| Q6 | Incompleteness | Unknown frontmatter fields? | Error on unknown fields. | Answered |
| Q7 | Ambiguity | Lowercase `skill.md` fallback? | Require `SKILL.md` (spec-literal). | Answered |
| Q8 | Incompleteness | Which recommendations become warnings? | Body line count (`>=500`), estimated body tokens (`>=5000`), file reference hygiene. Subjective guidance is a non-goal. | Answered |
| Q9 | Incompleteness | Positional input semantics? | Skill directories only, one or more; no recursion; no direct `SKILL.md` file paths. | Answered |
| Q10 | Ambiguity | Exit codes? | `0` valid, `1` validation failure, `2` usage error, `3` I/O failure. | Answered |
| Q11 | Ambiguity | Output contract and JSON shape? | Confirmed proposed contract: reports to stdout, usage errors to stderr, human lines `<path>: valid\|invalid`, JSON object `{valid, results:[{path, valid, errors, warnings}]}`, `-q` suppresses human stdout, color rules. | Answered |
| Q12 | Ambiguity | Go module path? | `github.com/cwink/skillcheck`. | Answered |

## Assumptions (not asked, made explicit)

| ID | Assumption | Rationale |
|----|------------|-----------|
| A1 | No NFKC normalization; name and directory basename are compared exactly. | Spec does not mention normalization; ASCII-only names make it moot. |
| A2 | `metadata` values must be YAML strings; numbers/bools/null/sequences/mappings are errors (no coercion). | Spec says "map from string keys to string values". |
| A3 | `license` may be any string including empty; `allowed-tools` may be any string including empty. | Spec states no length/non-empty constraint for these fields. |
| A4 | `compatibility` must be 1–500 characters (zero-length is invalid; whitespace-only is valid). | Spec says "1-500 characters if provided". |
| A5 | Markdown body may be empty. | Spec's minimal example has frontmatter only and body has "no format restrictions". |
| A6 | Subjective recommendations (description "what and when", recommended body sections, script quality, whether `compatibility` is necessary) are not checked. | Not deterministically testable without false positives; listed as non-goals. |
| A7 | File-reference detection covers Markdown inline links/images and inline-code path spans only; bare prose paths are not interpreted. | Deterministic, low-false-positive extraction. |
| A8 | Token estimate is `floor(rune_count(body) / 4)`. | Exact model tokenization is unavailable; documented heuristic. |
| A9 | Line count is total `SKILL.md` lines after CRLF→LF normalization; a trailing newline does not add an empty line. | Matches "Keep your main SKILL.md under 500 lines". |
| A10 | `--version` is a root-level flag; version string is `0.1.0` (overridable at build time). | Simple, testable contract. |
| A11 | Help/version output is never colored; color applies only to validation report labels. | Keeps help stable and script-friendly. |
| A12 | UTF-8 BOM is not stripped; file must start with `---`. | Spec-literal; BOM is non-goal. |
| A13 | YAML duplicate mapping keys are invalid YAML. | Ambiguous/duplicate metadata is a configuration error. |
| A14 | Paths are cleaned to absolute paths for reading and directory-name comparison; symlinks are not resolved. | Predictable parent directory name for `.` and relative paths. |
| A15 | `--json` with `-q` still prints JSON; `-q` only suppresses human stdout. | Machine output must remain available. |
