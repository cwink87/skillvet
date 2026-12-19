# Implementation Plan — skillvet

**Approach:** TDD. For each task, write requirement-named acceptance tests first, run them to confirm failure, then implement until green. Tests assert behavior at the validator and CLI boundaries, not internal implementation.

**Dependencies (Go modules, not mise binaries):**
- `github.com/spf13/cobra` for commands/help/flag parsing/suggestions.
- `gopkg.in/yaml.v3` for YAML parsing (verify duplicate-key rejection; add explicit detection if needed).

**Layout:**
- `internal/skill`: validation model, parser, rules, reference warnings.
- `internal/cli`: `Run(args []string, opts Options) int` with injectable stdout/stderr/env/TTY for black-box CLI tests; `Options{Stdout, Stderr io.Writer; Getenv func(string) string; StdoutIsTTY bool}`.
- `cmd/skillvet/main.go`: thin wiring to `os.Args`, `os.Stdout/Stderr`, `os.Getenv`, TTY detection via `os.Stdout.Stat()`.

---

## Block 1 — Tooling + validator core (R1–R10, R16.1–R16.3)

### Task 1.1 — Tooling scaffold, path checks, `SKILL.md` framing (R1, R2, R16)

**Declared file scope:**
- `mise.toml`
- `.golangci.yml`
- `go.mod`
- `go.sum`
- `internal/skill/validate_test.go` (tests first)
- `internal/skill/types.go`
- `internal/skill/parse.go`
- `internal/skill/validate.go`

**Tests written first (must fail before implementation):**
- `TestR1_Path_NotFound_IsIOFailure`
- `TestR1_Path_NotDirectory_IsIOFailure`
- `TestR1_SkillMD_Missing_MentionsSKILLMD`
- `TestR1_SkillMD_LowercaseOnly_RejectedWithRenameHint`
- `TestR1_SkillMD_Unreadable_IsIOFailure` (skip if euid 0)
- `TestR1_OptionalDirsAndFiles_Allowed`
- `TestR1_ParentDirName_UsesAbsoluteCleanedPath`
- `TestR2_Frontmatter_Missing`
- `TestR2_Frontmatter_Unclosed`
- `TestR2_Frontmatter_InvalidYAML`
- `TestR2_Frontmatter_DuplicateKey_InvalidYAML`
- `TestR2_Frontmatter_NotMapping` (empty, sequence, scalar)
- `TestR2_CRLF_Accepted`
- `TestR2_EmptyBody_Allowed`
- `TestR2_ParseFailure_SuppressesFieldChecks`

**Fail-to-pass check:** `mise exec -- go test ./internal/skill` fails (missing package/symbols or failing assertions) before implementation; passes after.

**Implementation notes:**
- `mise.toml`: `[tools] go = "1.27.4"`, `golangci-lint = "2.16.0"`; tasks `test = "go test ./..."`, `lint = "golangci-lint run"`, `build = "go build -o skillvet ./cmd/skillvet"` (writes `./skillvet`).
- `.golangci.yml`: enable `govet`, `errcheck`, `staticcheck`, `gofmt`/`goimports`-equivalent checks; disable noisy linters.
- CRLF→LF normalization; exact `---` delimiter lines; YAML parse into `map[string]any`/`yaml.Node`; mapping check; body extraction.
- `Result{Path string; Valid bool; Errors, Warnings []Finding; IOFailure bool}`; `Finding{Code, Message string}`.

**Verification commands:**
- `mise exec -- go test ./internal/skill`
- `mise exec -- go vet ./...`
- `mise exec -- go build ./...`

### Task 1.2 — Field rules (R3–R9)

**Declared file scope:**
- `internal/skill/validate_test.go` (append tests first)
- `internal/skill/validate.go`

**Tests written first (must fail against Task 1.1):**
- `TestR3_UnknownFields_ReportedSorted`
- `TestR3_AllAllowedFields_Accepted`
- `TestR4_Name_*`: missing, non-string, empty, too-long (65), exact 64 valid, invalid chars (uppercase/unicode/underscore/space), leading hyphen, trailing hyphen, consecutive hyphens, directory mismatch (message includes both names), multiple violations.
- `TestR5_Description_*`: missing, non-string, empty, whitespace-only, 1024 valid, 1025 too long.
- `TestR6_License_*`: non-string error; empty string valid.
- `TestR7_Compatibility_*`: non-string, empty (0), 1 valid, 500 valid, 501 too long.
- `TestR8_Metadata_*`: non-mapping (null/list/scalar), non-string key, non-string values (int/float/bool/null/list), quoted strings valid, empty map valid, sorted deterministic reporting.
- `TestR9_AllowedTools_*`: non-string error; normal and empty strings valid.

**Fail-to-pass check:** `mise exec -- go test ./internal/skill` fails on the new tests before implementation; passes after.

**Verification commands:** same as Task 1.1.

### Task 1.3 — Warnings (R10)

**Declared file scope:**
- `internal/skill/validate_test.go` (append tests first)
- `internal/skill/validate.go`
- `internal/skill/references.go`

**Tests written first (must fail against Task 1.2):**
- `TestR10_Lines_499NoWarning_500Warning`
- `TestR10_Tokens_19999RunesNoWarning_20000RunesWarning`
- `TestR10_Reference_RelativeExisting_NoWarning`
- `TestR10_Reference_Missing_Warns`
- `TestR10_Reference_Absolute_Warns`
- `TestR10_Reference_EscapesRoot_Warns`
- `TestR10_Reference_TooDeep_Warns`
- `TestR10_Reference_InlineCodePath_Checked`
- `TestR10_Reference_ExternalURLAndAnchor_Ignored`
- `TestR10_Reference_FragmentStripped`
- `TestR10_Reference_DuplicateWarningsDeduped`
- `TestR10_Warnings_DoNotAffectValidity`
- `TestR10_WarningOrder_Deterministic`

**Fail-to-pass check:** `mise exec -- go test ./internal/skill` fails on warning tests before implementation; passes after.

**Block 1 gate verification:**
- `mise exec -- go test ./...`
- `mise exec -- go vet ./...`
- `mise exec -- go build ./...`
- `mise exec -- golangci-lint run`
- File inventory: `git status --porcelain` shows only declared files plus pre-existing `docs/`, `.agents/`, and deleted root research file.
- Record results in `docs/spec/audit-log.md`; request human approval before Block 2.

---

## Block 2 — CLI, docs, verification (R11–R17)

### Task 2.1 — CLI behavior and wiring (R11–R15)

**Declared file scope:**
- `internal/cli/run_test.go` (tests first)
- `internal/cli/run.go`
- `cmd/skillvet/main.go`

**Tests written first (must fail before implementation):**
- `TestR11_MultiplePaths_AllValidatedInOrder`
- `TestR11_DuplicatePaths_ReportedEachTime`
- `TestR11_OverallValid_IsConjunction`
- `TestR12_ExitCodes_*`: valid 0; invalid 1; warnings 0; usage 2; I/O 3; I/O beats validation 3.
- `TestR13_Help_*`: no args concise help stdout exit 2; root `--help`/`-h`/`help`; validate `--help`/`-h`/`help validate`; help appended after args ignores them; help/version do not read files.
- `TestR13_Version_PrintsVersionExit0`
- `TestR13_UnknownCommand_SuggestsValidate`
- `TestR13_NoCatchAll_And_NoAbbreviations`
- `TestR13_MissingPaths_ErrorStderrExit2`
- `TestR13_UnknownFlag_ErrorStderrExit2`
- `TestR13_FlagsOrderIndependent_And_DoubleDash`
- `TestR13_HelpContent_RequiredSections`
- `TestR14_HumanOutput_ExactFormat`
- `TestR14_JSONOutput_SchemaAndArrays`
- `TestR14_JSON_NoHumanOutputNoANSI`
- `TestR14_Quiet_SuppressesHumanStdout`
- `TestR14_Quiet_DoesNotSuppressJSON`
- `TestR14_Color_FORCECOLOR_NO_COLOR_NoColorFlag_NonTTY`
- `TestR14_StdoutStderrSeparation`
- `TestR14_DeterministicOutput`
- `TestR15_ActionableMessages_NoStackTraces`

**Fail-to-pass check:** `mise exec -- go test ./internal/cli` fails before implementation; passes after.

**Implementation notes:**
- Cobra root with `SilenceUsage`/`SilenceErrors`, `CompletionOptions.DisableDefaultCmd = true`, custom `SetOut/SetErr`, custom help/usage templates meeting R13.7–R13.9, `SuggestionsMinimumDistance = 2`.
- `validate` flags: `--json`, `-q/--quiet`, `--no-color`; root persistent `--help`, `-h`; root `--version` prints `skillvet 0.1.0`.
- Human/JSON renderers; color decision per R14.5; quiet per R14.4.
- Exit-code aggregation: usage 2 handled by CLI; I/O 3 over validation 1 over valid 0.
- `main.go` detects TTY via `os.Stdout.Stat().Mode()&os.ModeCharDevice != 0`.

**Verification commands:**
- `mise exec -- go test ./...`
- `mise exec -- go vet ./...`
- `mise exec -- golangci-lint run`
- `mise exec -- go build ./...`

### Task 2.2 — README and final verification (R16, R17)

**Declared file scope:**
- `README.md`
- `docs/spec/audit-log.md`

**Acceptance checks:**
- README contains: mise commands, usage examples, exit codes 0/1/2/3, human/JSON output contract, full rule/error code table, warning codes, non-goals.
- `mise run test`, `mise run lint`, `mise run build` succeed.
- Manual black-box smoke checks of built binary (`./skillvet validate` on valid/invalid temp skills, `--json`, `--help`, `--version`).
- File inventory check shows no undeclared files.

**Final verification commands:**
- `mise exec -- go test ./...`
- `mise exec -- go vet ./...`
- `mise exec -- golangci-lint run`
- `mise exec -- go build ./...`
- `mise run test && mise run lint && mise run build`
- `git status --porcelain`

---

## Test-to-requirement traceability

| Requirement | Primary tests |
|-------------|---------------|
| R1 | `TestR1_*` (skill package + CLI exit tests) |
| R2 | `TestR2_*` |
| R3–R9 | `TestR3_*` … `TestR9_*` |
| R10 | `TestR10_*` |
| R11–R12 | `TestR11_*`, `TestR12_*` (CLI) |
| R13 | `TestR13_*` (CLI) |
| R14 | `TestR14_*` (CLI) |
| R15 | `TestR15_*` (CLI) + message assertions in field tests |
| R16 | mise commands + test/lint/build gate checks |
| R17 | README content review + smoke checks |

## Risks / open items

- `yaml.v3` duplicate-key behavior must be verified; if it does not reject duplicates, add an explicit duplicate-key check via `yaml.Node`.
- Cobra default help/usage/error formatting must be overridden to satisfy stdout/stderr, exit codes, and help-content requirements.
- Unreadable-file test depends on non-root execution; skip when `os.Geteuid() == 0`.
- Reference extraction regex must avoid matching images/links incorrectly; covered by R10 tests.

---

## Follow-up 2 — additional mechanical validations (R9.2, R10.1, R10.3–R10.7)

**Scope:** implement the five additional mechanical validations requested after the initial delivery:
1. `allowed-tools` token shape validation.
2. Complete Markdown file-reference extraction using a CommonMark parser.
3. Nested reference-chain and cycle traversal.
4. Referenced-file size warnings.
5. Body-only line counting for `skill-md-too-many-lines`.

**Declared file scope:**
- `go.mod`, `go.sum`
- `internal/skill/validate.go`
- `internal/skill/references.go`
- `internal/skill/validate_test.go`
- `internal/skill/references_test.go` (new)
- `internal/cli/run_test.go`
- `README.md`
- `docs/spec/{behavioral-spec,clarification-log,context-map,plan,audit-log}.md`

### Task F2.1 — `allowed-tools` shape and body-only line count (R9.2, R10.1)

**Tests first (must fail before implementation):**
- Update `TestR9_AllowedTools_TypeAndValues`: empty and whitespace-only strings produce `allowed-tools-format`; multiple spaces/tabs/newlines and leading/trailing whitespace are valid; non-string remains `allowed-tools-type`.
- Update `TestR10_Lines_499NoWarning_500Warning`: boundary counts Markdown body lines only; frontmatter lines excluded.
- Update CLI warning fixtures/messages (`makeWarningOnlySkill`, `TestR14_HumanOutput_ExactFormat`) to 500 body lines and the new message.
- `TestR10_Warnings_DoNotAffectValidity` uses 500 body lines.

**Implementation:** `validateAllowedTools` checks `len(strings.Fields(value)) == 0`; `validateWarnings` counts `doc.body` lines.

### Task F2.2 — Markdown extraction, chains, cycles, referenced-file sizes (R10.3–R10.7)

**Tests first (must fail before implementation; `internal/skill/references_test.go`):**
- `TestR10_Reference_ReferenceStyleLink_Checked` (resolved definition; existing and missing targets)
- `TestR10_Reference_HTML_Checked` (`<a href>` and `<img src>`; external href ignored)
- `TestR10_Reference_Autolink_Ignored` (external URL/mailto autolinks ignored)
- `TestR10_Reference_CodeBlock_SinglePathTokenChecked` (fenced and indented single-token lines; shell command lines ignored; Markdown link syntax in code fence ignored)
- `TestR10_Reference_InlineCode_PathLikeTokenChecked` (`REFERENCE.md` checked; `v1.2`/non-path ignored)
- `TestR10_Reference_Chain_SecondHop_Warns` (`reference-chain-too-deep` with source/target; direct reference allowed)
- `TestR10_Reference_Chain_Cycle_Warns` (mutual cycle and self-cycle emit `reference-cycle`, no infinite recursion)
- `TestR10_Reference_Chain_Diamond_ParsesOnce` (size warning not duplicated; chain warnings per source)
- `TestR10_Reference_Chain_NonMarkdownNotTraversed` (scripts/assets not parsed)
- `TestR10_Reference_Chain_NestedHygiene` (nested missing/absolute/escape/too-deep checks)
- `TestR10_Reference_FileSize_LinesBoundary` (499/500 lines)
- `TestR10_Reference_FileSize_TokensBoundary` (19,999/20,000 runes)
- `TestR10_Reference_FileSize_OrderBeforeNestedReferences`
- `TestR10_Reference_WarningOrder_DFS` (deterministic depth-first order and dedupe)

**Implementation:**
- Add `github.com/yuin/goldmark` and `golang.org/x/net/html` modules.
- Parse Markdown AST in document order; extract Link/Image destinations, AutoLink URLs, raw HTML `<a href>`/`<img src>`, path-like CodeSpan content, and single path-like tokens from FencedCodeBlock/CodeBlock lines.
- Replace regex scanner; preserve existing reference classification and `(code, source, target)` dedupe.
- Add depth-first traversal of referenced `.md`/`.markdown` files with ancestor cycle detection, visited-file set, nested hygiene checks, chain warnings, and size warnings.

### Task F2.3 — Docs and verification (R16, R17)

- Update `README.md` rule/warning tables and output examples for `allowed-tools-format`, body-only line count, new reference extraction constructs, `reference-chain-too-deep`, `reference-cycle`, `reference-file-too-many-lines`, `reference-file-too-many-tokens`.
- Update `docs/spec/audit-log.md` with TDD evidence, inventory, verification, and measurements.

**Verification commands:**
- `mise exec -- go test ./...`
- `mise exec -- go vet ./...`
- `mise exec -- go build ./...`
- `mise exec -- golangci-lint run`
- `mise run test && mise run lint && mise run build`
- `git status --porcelain` inventory check

---

## Follow-up 3 — heuristic lint layer (`skillvet lint`)

**Scope:** add a separate advisory heuristic layer as the `lint` command. `validate` remains unchanged (output, codes, exit codes, tests). License linting/validation is excluded.

**Declared file scope:**
- `internal/skill/lint.go` (new)
- `internal/skill/lint_test.go` (new)
- `internal/cli/run.go`
- `internal/cli/run_test.go`
- `README.md`
- `docs/spec/{behavioral-spec,clarification-log,context-map,plan,audit-log}.md`

### Task L-A — Lint core heuristics and prerequisites (L1–L6)

**Tests first (`internal/skill/lint_test.go`, must fail before implementation):**
- `TestL1_Lint_Prerequisites`: missing path, file path, missing SKILL.md, unparseable frontmatter produce `InputError`; parseable skill with field validation errors still lints; missing/empty description skips description rules.
- `TestL2_Lint_FindingModel_Dedupe`: findings have non-empty code/message/confidence/evidence; deterministic order; duplicate `(code,evidence)` emitted once.
- `TestL3_Description_TooShort`: 39/40 character boundary; evidence truncation at 80 runes.
- `TestL3_Description_MissingWhen`: descriptions with/without cues (`use when`, `when`, `use this skill`, etc.).
- `TestL3_Description_NotImperative`: non-imperative prefixes warn; imperative descriptions do not.
- `TestL4_Body_Empty`: empty/whitespace body emits only `body-empty`.
- `TestL4_Body_MissingHeadings`: heading/no-heading cases (ATX and setext).
- `TestL4_Body_MissingSteps`: ordered list or step-like heading suppresses warning; plain prose warns.
- `TestL4_Body_MissingExamples`: code block or example keywords suppress warning.
- `TestL4_Body_MissingEdgeCases`: edge-case/error keywords suppress warning.
- `TestL5_Scripts_ExecutableBit`: non-executable warns; executable no warning; Windows skip assumption.
- `TestL5_Scripts_Shebang`: known script extension missing shebang warns; `.ps1` excluded; present shebang passes.
- `TestL5_Scripts_ShellErrorHandling`: shell script with/without `set -e` / `set -o errexit`; non-shell ignored.
- `TestL5_Scripts_Usage`: missing/present `usage` / `--help`; sorted file order; missing `scripts/` produces none; unreadable skipped.
- `TestL6_ReferenceFocus_NoHeadings`: referenced Markdown with/without headings; empty referenced file no warning; nested traversal; non-Markdown skipped.
- `TestL6_ReferenceFocus_ManySections`: 8/9 level-1/2 sections boundary; level-3 headings ignored; diamond/cycle safe.

**Implementation:** `internal/skill/lint.go` with `Lint(path string) LintResult`, `LintFinding{Code, Message, Confidence, Evidence}`, shared parser/reference helpers; goldmark AST helpers for headings/code blocks/ordered lists.

### Task L-B — Lint CLI and output (L7–L8)

**Tests first (`internal/cli/run_test.go`, must fail before implementation):**
- `TestL7_Lint_ExitCodes`: default 0 with findings; `--strict` 1 with findings; `--strict` 0 without findings; prerequisite failure 3; 3 beats strict 1; usage 2.
- `TestL8_Lint_HumanOutput_ExactFormat`: `<path>: ok`, `1 finding`, `N findings`, indented warning line with code/confidence/message/evidence.
- `TestL8_Lint_JSONOutput_Schema`: dedicated `{results:[{path,findings:[{code,message,confidence,evidence}]}]}`, arrays, no ANSI, one line + newline, input-failed paths omitted.
- `TestL8_Lint_QuietAndColor`: `-q` suppresses human stdout but not JSON; FORCE_COLOR/NO_COLOR/--no-color behavior.
- `TestL8_Lint_Help`: `lint --help`, `lint -h`, `help lint`, root help lists `lint`; content includes flags/exit codes/URL.
- `TestL8_Lint_FlagsOrderIndependent`: `lint path --strict`, `lint --strict path`, persistent flags before/after subcommand.
- `TestL8_Lint_ValidateUnchanged`: `validate` still emits only validation behavior (regression check).

**Implementation:** add `newLintCmd`, lint flag `--strict`, human/JSON renderers, help, root command registration; keep validate path untouched.

### Task L-C — Docs and verification

- Update `README.md` with `lint` usage, flags, exit codes, human/JSON schema, all lint codes/confidence/evidence, thresholds, non-goals (license linting excluded).
- Update `docs/spec/audit-log.md` with approvals, TDD evidence, inventory, verification, measurements.

**Verification commands:**
- `mise exec -- go test ./...`
- `mise exec -- go vet ./...`
- `mise exec -- go build ./...`
- `mise exec -- golangci-lint run`
- `mise run test && mise run lint && mise run build`
- `git status --porcelain`

---

## Follow-up 4 — corpus audit command (`skillvet audit`)

**Scope:** add a separate corpus-level audit command comparing multiple skill directories. `validate` and `lint` remain unchanged. Discovery is explicit skill directories only; no recursion. Checks: duplicate skill name, metadata key value conflicts, description duplicate/similarity, duplicate trigger phrases.

**Declared file scope:**
- `internal/skill/audit.go` (new)
- `internal/skill/audit_test.go` (new)
- `internal/cli/run.go`
- `internal/cli/run_test.go`
- `README.md`
- `docs/spec/{behavioral-spec,clarification-log,context-map,plan,audit-log}.md`

### Task C-A — Audit core checks (C1–C6)

**Tests first (`internal/skill/audit_test.go`, must fail before implementation):**
- `TestC1_Audit_PrerequisitesAndDedupe`: missing/unparseable path errors; field errors do not block; duplicate path deduped; deterministic analysis order; skills sorted.
- `TestC2_Audit_FindingModelAndOrdering`: non-empty code/message/confidence/evidence/skills; group ordering; dedupe.
- `TestC3_Audit_DuplicateName`: two/three skills same name -> one finding with sorted skills; missing/non-string/empty names skipped; different names no finding.
- `TestC4_Audit_MetadataConflict`: differing values warn with sorted values/skills; identical values no warning; non-string entries skipped; sorted keys.
- `TestC5_Audit_DescriptionDuplicate`: identical normalized token sets -> high-confidence duplicate; punctuation/case/stopword normalization; empty/non-string skipped; pair ordering.
- `TestC5_Audit_DescriptionSimilar`: Jaccard 0.6 boundary (below/at/above), min 3 tokens, duplicate pairs not also similar, labels fallback to path, pair ordering.
- `TestC6_Audit_TriggerPhrase`: markers `when`/`whenever`/`use when`/`use for`/`use to`/`use this skill when/for`; sentence punctuation bounds; >=2 non-stopword tokens; shared phrase grouping/sorting; dedupe per skill; missing phrase no finding.

**Implementation:** `internal/skill/audit.go` with `Audit(paths []string) AuditResult`, `AuditFinding{Code, Message, Confidence, Evidence, Skills}`, `AuditInputError{Message}`; shared parse/frontmatter helpers; deterministic lexical tokenization/Jaccard/trigger extraction.

### Task C-B — Audit CLI and output (C7–C8)

**Tests first (`internal/cli/run_test.go`, must fail before implementation):**
- `TestC7_Audit_ExitCodes`: advisory 0 with findings; `--strict` 1 with findings; `--strict` 0 no findings; prerequisite failure 3; 3 beats strict 1; usage 2.
- `TestC8_Audit_HumanOutput_ExactFormat`: `audit: ok`, `audit: 1 finding`, `audit: N findings`, indented warning line with code/confidence/message/evidence/skills.
- `TestC8_Audit_JSONOutput_Schema`: dedicated `{findings:[{code,message,confidence,evidence,skills:[...]}]}`, arrays, no ANSI, one line + newline; failed paths omitted.
- `TestC8_Audit_QuietAndColor`: `-q` suppresses human stdout but not JSON; color detection.
- `TestC8_Audit_Help`: `audit --help`, `audit -h`, `help audit`, root/concise help list `audit`; content includes flags/exit codes/URL; help ignores other args.
- `TestC8_Audit_MissingPathsUsage`: stderr error + audit usage, exit 2.
- `TestC8_Audit_FlagsOrderIndependent`: `audit --strict paths`, `audit paths --strict`; persistent flags before/after subcommand.
- `TestC8_Audit_ValidateLintUnchanged`: validate/lint behavior unchanged on corpus fixtures.

**Implementation:** add `newAuditCmd`, `runAudit`, dedicated audit human/JSON renderers, `errMissingAuditPaths`, root/concise help updates.

### Task C-C — Docs and verification

- Update `README.md` with `audit` usage, flags, exit codes, human/JSON schema, all audit codes/confidence/evidence/thresholds/stopwords/trigger markers, non-goals.
- Update `docs/spec/audit-log.md` with approvals, TDD evidence, inventory, verification, measurements.

**Verification commands:**
- `mise exec -- go test ./...`
- `mise exec -- go vet ./...`
- `mise exec -- go build ./...`
- `mise exec -- golangci-lint run`
- `mise run test && mise run lint && mise run build`
- `git status --porcelain`

---

## Follow-up 5 — LLM review command (`skillvet review`)

**Scope:** add an opt-in LLM-assisted rubric review command using an OpenAI-compatible HTTP endpoint. `validate`, `lint`, and `audit` remain unchanged. No network calls unless `review` is invoked with configured provider. Exactly one skill directory path.

**Declared file scope:**
- `internal/skill/review.go` (new)
- `internal/skill/review_test.go` (new)
- `internal/cli/run.go`
- `internal/cli/run_test.go`
- `README.md`
- `docs/spec/{behavioral-spec,clarification-log,context-map,plan,audit-log}.md`

### Task V-A — Review core: bundle, prompt, provider, response validation, cache (V1–V6)

**Tests first (`internal/skill/review_test.go`, must fail before implementation):**
- `TestV1_Review_Prerequisites`: missing/unparseable path errors; field validation errors do not block; success path with fake HTTP server.
- `TestV2_Review_RequestShape`: POST path `/chat/completions`, endpoint normalization (base URL with/without trailing slash and with `/chat/completions`), model, temperature 0, two messages, Authorization Bearer when key set and absent otherwise, system prompt contains rubric IDs/schema.
- `TestV2_Review_Timeout`: slow server with short timeout returns error.
- `TestV3_Review_Bundle`: manifest lists all files sorted with size/kind/included/truncated; included order SKILL.md, referenced Markdown DFS, scripts sorted; binary/non-UTF8 scripts omitted from content; caps 64 KiB/file and 256 KiB total with rune-boundary truncation; bundle excludes absolute skill path.
- `TestV4_V5_Review_ResponseValidation`: valid findings accepted/sorted/deduped; empty findings valid; missing/null findings array, invalid JSON, unknown rubric, invalid severity/confidence, empty evidence/suggestion rejected.
- `TestV5_Review_ProviderErrors`: non-2xx, malformed envelope, empty choices, missing content, malformed content JSON -> error.
- `TestV6_Review_Cache`: first call hits server, second same input/model/baseURL hits cache (no server call); different model/content misses; corrupt cache treated as miss; `NoCache` skips read/write; cache dir absent disables cache; write failure ignored.

**Implementation:** `internal/skill/review.go` with `ReviewOptions`, `ReviewFinding`, `ReviewResult`, `Review`; bundle builder using shared parser/reference/script helpers; prompt constants; OpenAI-compatible HTTP client; response schema validation; normalized sorting/dedupe; SHA-256 file cache.

### Task V-B — Review CLI and output (V7–V8)

**Tests first (`internal/cli/run_test.go`, must fail before implementation):**
- `TestV7_Review_ExitCodes`: advisory 0 with findings; `--strict` 1 with findings; `--strict` 0 clean; prerequisite failure 3; provider failure 3; input/provider beats strict 1; missing base URL/model 2; unreadable API key file 3; missing args/extra args/unknown flag/invalid timeout 2.
- `TestV8_Review_HumanOutput_ExactFormat`: `review: ok`, `review: 1 finding`, `review: N findings`, `  warning [rubric_id] (confidence): suggestion (evidence)`, info severity label.
- `TestV8_Review_JSONOutput_Schema`: `{results:[{path,findings:[{rubric_id,severity,confidence,evidence,suggestion}]}]}`, arrays, no ANSI, one line; failed path prints `{"results":[]}`.
- `TestV8_Review_ConfigAndCache`: flags vs env fallback precedence; API key file vs env; `--no-cache`; XDG_CACHE_HOME cache hit avoids second HTTP call; `--timeout`.
- `TestV8_Review_QuietAndColor`: `-q` suppresses human stdout but not JSON; color detection.
- `TestV8_Review_Help`: `review --help`, `review -h`, `help review`, root/concise help list `review`; content includes flags/env vars/exit codes/URL; help ignores other args.
- `TestV8_Review_MissingAndExtraArgsUsage`: stderr error + review usage, exit 2.
- `TestV8_Review_FlagsOrderIndependent`: `review --strict path`, `review path --strict`; persistent flags before/after subcommand.
- `TestV8_Review_OtherCommandsUnchanged`: validate/lint/audit outputs unchanged.

**Implementation:** add `newReviewCmd`, `runReview`, review human/JSON renderers, `errMissingReviewPaths`/extra-args usage, config resolution, cache dir resolution, root/concise help updates.

### Task V-C — Docs and verification

- Update `README.md` with `review` usage, flags/env vars, exit codes, human/JSON schema, rubric IDs, bundle caps, response schema, caching, non-goals/security.
- Update `docs/spec/audit-log.md` with approvals, TDD evidence, inventory, verification, measurements.

**Verification commands:**
- `mise exec -- go test ./...`
- `mise exec -- go vet ./...`
- `mise exec -- go build ./...`
- `mise exec -- golangci-lint run`
- `mise run test && mise run lint && mise run build`
- `git status --porcelain`

---

## Follow-up 6 — LLM eval command (`skillvet eval`)

**Scope:** add a separate single-run LLM behavioral evaluation command. `validate`, `lint`, `audit`, and `review` remain unchanged. Eval reads cases from `<skill>/evals/evals.json` by default (`--evals` overrides), runs each case once against an OpenAI-compatible chat endpoint with the full review bundle in the system message, grades with deterministic assertions plus an LLM judge when `expected_output` is present, and reports pass/fail results. No cache, no script execution, no paired runs or repeat trials.

**Declared file scope:**
- `internal/skill/eval.go` (new)
- `internal/skill/eval_test.go` (new)
- `internal/skill/llm.go` (new; shared provider helper extracted from `review.go`)
- `internal/skill/review.go` (refactor to use shared provider helper; behavior unchanged)
- `internal/cli/run.go`
- `internal/cli/run_test.go`
- `README.md`
- `docs/spec/{behavioral-spec,clarification-log,context-map,plan,audit-log}.md`

### Task E-A — Eval core: manifest, inputs, prompts, execution, grading, judge (E1–E6)

**Tests first (`internal/skill/eval_test.go`, must fail before implementation):**
- `TestE1_Eval_PrerequisitesAndManifestPath`: missing/unparseable skill errors; field errors tolerated; default `evals/evals.json`; `--evals` override; missing/unreadable/invalid manifest errors; no provider call on manifest errors.
- `TestE2_Eval_ManifestSchema`: required non-empty `cases`; unknown top-level/case/assertion fields rejected; unique non-empty ids; non-empty prompt; expected_output/assertion validation; regex compile; empty assertions without expected_output rejected; input_files shape; case order preserved; error messages identify case/field.
- `TestE3_Eval_InputFilesAndPrompt`: relative resolution against manifest dir; absolute/escape rejection; missing/dir/non-text errors; per-file 64 KiB and total 256 KiB caps with UTF-8 rune-boundary truncation and `truncated` flag; user message JSON shape; system message contains instruction + review bundle; eval manifest and input files excluded from bundle manifest/content; no absolute skill path; request shape/model/temperature/auth headers.
- `TestE4_Eval_ExecutionAndProviderErrors`: provider failures (network/timeout/non-2xx/bad envelope/empty content) recorded as case errors and remaining cases continue; config prerequisites; no cache (repeat calls hit provider twice).
- `TestE5_Eval_AssertionsAndJudge`: contains/not_contains/regex/exact boundaries; all assertions must pass; judge runs only with expected_output and successful execution, including when assertions fail; judge model/request/payload; judge response schema validation; case passes iff assertions and judge pass; judge errors are case errors preserving output/assertions.
- `TestE6_Eval_ExitCodesAndResults`: result model/order/arrays/judge null/error strings; exit 0 all pass, 1 failures without errors, 3 any case error with precedence over 1; manifest/config error distinctions; deterministic output; no filesystem writes.

**Implementation:** `internal/skill/eval.go` with `EvalOptions`, `EvalResult`, `EvalCaseResult`, `EvalAssertionResult`, `EvalJudgeResult`, `Eval`; strict JSON manifest decoder; input file loader with lexical containment and caps; execution/judge prompts; shared provider helper in `internal/skill/llm.go` used by `review.go` and `eval.go`; assertion/judge evaluation; result assembly.

### Task E-B — Eval CLI and output (E7–E8)

**Tests first (`internal/cli/run_test.go`, must fail before implementation):**
- `TestE7_Eval_ExitCodes`: all pass 0; assertion fail 1; judge fail 1; missing/extra args 2; unknown flag 2; missing base/model 2; invalid timeout 2; skill missing 3; manifest missing/invalid 3; unreadable API key file 3; case provider/judge error 3; error beats failure 1; `--json` pre-case exit-3 prints `{"results":[]}`; config error stdout empty even with `--json`.
- `TestE8_Eval_HumanOutput_ExactFormat`: `eval: ok` + pass lines; `eval: P/T cases passed` + pass/fail/error lines; failed assertion reasons in order; judge failed reason; error lines; quiet suppresses human stdout.
- `TestE8_Eval_JSONOutput_Schema`: `{results:[{path,cases:[{id,passed,output,assertions,judge,error}]}]}`, arrays, judge null/object, error strings, empty results on pre-case errors, no ANSI, one line + newline, `-q` does not suppress JSON.
- `TestE8_Eval_ConfigAndFlags`: flags override env; `--judge-model` > `SKILLVET_LLM_JUDGE_MODEL` > execution model; API key file vs env; `--evals` override; timeout; repeated invocation calls provider twice (no cache); flags order-independent after `eval` and persistent flags before/after.
- `TestE8_Eval_QuietAndColor`: quiet behavior; FORCE_COLOR/NO_COLOR/--no-color/TTY color rules; JSON/help never colored.
- `TestE8_Eval_Help`: `eval --help`, `eval -h`, `help eval`; root/concise help list `eval`; content includes flags/env vars/exit codes/URL; help ignores other args.
- `TestE8_Eval_MissingAndExtraArgsUsage`: stderr error + eval usage + hint, stdout empty, exit 2.
- `TestE8_Eval_OtherCommandsUnchanged`: validate/lint/audit/review outputs and exit contracts unchanged.

**Implementation:** add `newEvalCmd`, `runEval`, eval human/JSON renderers, `errEvalArgs`, config/env/judge-model resolution, eval manifest path resolution, root/concise help updates.

### Task E-C — Docs and verification

- Update `README.md` with `eval` usage, flags/env vars, exit codes, manifest schema, assertion types, input-file caps, execution/judge request and response schema, output contracts, non-goals (no paired/repeat/cache/scripts).
- Update `docs/spec/audit-log.md` with approvals, TDD evidence, inventory, verification, measurements.

**Verification commands:**
- `mise exec -- go test ./...`
- `mise exec -- go vet ./...`
- `mise exec -- go build ./...`
- `mise exec -- golangci-lint run`
- `mise run test && mise run lint && mise run build`
- `git status --porcelain`

---

## Follow-up 7 — Research-guided Phase 1

**Scope:** implement Phase 1 from `NOTES.md`: research-guided lint heuristics, review prompt v2 rubrics, and eval per-case token/duration metrics. `validate`, `audit`, and all existing human output/exit contracts remain unchanged. No new CLI flags or commands.

**Declared file scope:**
- `internal/skill/lint.go`
- `internal/skill/lint_test.go`
- `internal/skill/review.go`
- `internal/skill/review_test.go`
- `internal/skill/llm.go`
- `internal/skill/eval.go`
- `internal/skill/eval_test.go`
- `internal/cli/run.go`
- `internal/cli/run_test.go`
- `README.md`
- `NOTES.md`
- `docs/spec/{behavioral-spec,clarification-log,context-map,plan,audit-log}.md`

### Task P1-A — Research-guided lint heuristics (L4.6–L4.8, L6.3, AC51)

**Tests first (`internal/skill/lint_test.go`, must fail before implementation):**
- `TestL4_Body_MissingGrounding`: missing/present grounding word-prefix cases; evidence/confidence low; substring safety (`metadata` does not satisfy `data`).
- `TestL4_Body_MissingVerification`: missing/present verification stem cases (`verify`, `validate`, `check`, `test`, `confirm`, `assert`, `lint`); low confidence/evidence.
- `TestL4_Body_MissingRecovery`: missing/present recovery stem cases (`error`, `fail`, `fallback`, `recover`, `retry`, `troubleshoot`, `exception`); low confidence/evidence.
- `TestL6_ReferenceFocus_MissingLoadGuidance`: no finding without traversed Markdown; finding when referenced Markdown exists and body lacks load cues; no finding for `read`/`when`/`if`/`need`/`detail` cues; emitted once after per-file reference findings; body-empty skips body heuristics.
- Update existing lint fixtures/ordering expectations to include the new body/reference findings where appropriate; preserve existing heuristic behavior and exact ordering.

**Implementation:** add ASCII word-token prefix matching helper; add L4.6–L4.8 in `lintBodyFindings`; add L6.3 in `lintReferenceFocus`; update ordering/dedupe behavior.

### Task P1-B — Review prompt v2 rubrics (V4.1, V6.3, AC52)

**Tests first (`internal/skill/review_test.go`, must fail before implementation):**
- Update `TestV2_Review_RequestShape` to assert all 11 rubric IDs in prompt in order (existing 6 + 5 new).
- Add `TestV4_Review_PromptV2Rubrics`: prompt version 2 marker/instructions include new rubric descriptions; response findings using each new rubric are accepted and sorted by rubric order; old six still accepted; license excluded.
- Add cache invalidation test: write a version-1 cache entry for the bundle and verify Review with prompt version 2 misses it and calls provider, then caches under the new key.

**Implementation:** bump `reviewPromptVersion` to `2`; append `grounding-verification`, `scope-coherence`, `trigger-precision`, `recovery-gotchas`, `reference-load-guidance` to rubric order and prompt; existing validation/sort/dedupe handles them.

### Task P1-C — Eval metrics and CLI JSON (E4.8, E5.5, E7, AC53)

**Tests first (`internal/skill/eval_test.go` and `internal/cli/run_test.go`, must fail before implementation):**
- `TestE4_Eval_UsageCapture`: fake provider returns `usage`; missing/non-numeric usage defaults to zeros; execution + judge usage summed per case; failed execution/judge preserves captured usage behavior.
- `TestE6_Eval_Metrics`: case results include non-negative `duration_ms` and `usage`; error cases include metrics fields with zero usage when no provider response; deterministic order preserved.
- Update/add CLI JSON tests: `TestE8_Eval_JSONOutput_Schema` asserts `duration_ms` and `usage` fields present on success and error cases; human output tests unchanged; other commands unchanged.

**Implementation:** extend `chatResponse`/`postChatCompletion` to return `chatUsage`; ignore usage in review; accumulate execution+judge usage and measure case duration in `Eval`; add `EvalUsage` and `DurationMS` to `EvalCaseResult`; update CLI `evalJSONCase`/`writeEvalJSON` to emit metrics.

### Task P1-D — Docs and verification

- Update `README.md` with new lint codes, review v2 rubric IDs/cache invalidation, and eval JSON metrics fields.
- Update `NOTES.md` Phase 1 checkboxes to complete.
- Update `docs/spec/audit-log.md` with approvals, TDD evidence, inventory, verification, measurements.

**Verification commands:**
- `mise exec -- go test ./...`
- `mise exec -- go vet ./...`
- `mise exec -- go build ./...`
- `mise exec -- golangci-lint run`
- `mise run test && mise run lint && mise run build`
- `git status --porcelain`

---

## Follow-up 8 — Research-guided Phase 2

**Scope:** implement Phase 2 from `NOTES.md`: eval repeat trials (`--runs`, `--pass-threshold`), paired with-skill/without-skill evaluation (`--paired`), and assertion hygiene reporting. Default single-run output/exit contracts remain unchanged; extended output applies only when `--runs > 1` or `--paired`.

**Declared file scope:**
- `internal/skill/eval.go`
- `internal/skill/eval_test.go`
- `internal/cli/run.go`
- `internal/cli/run_test.go`
- `README.md`
- `NOTES.md`
- `docs/spec/{behavioral-spec,clarification-log,context-map,plan,audit-log}.md`

### Task P2-A — Eval core: repeat trials, paired runs, assertion hygiene (E9–E11, AC54–AC56)

**Tests first (`internal/skill/eval_test.go`, must fail before implementation):**
- `TestE9_Eval_RepeatTrials`: `Runs` executes N times per case; run order; per-run output/assertions/judge/error/metrics; `pass_rate`; default threshold 1.0; custom threshold boundary; case aggregate fields from last run; any run error -> case error and remaining runs/cases continue; case-level input error produces empty runs/pass_rate 0; usage/duration sums.
- `TestE10_Eval_Paired`: per-run order with-skill then without-skill; without-skill request has no skill bundle and uses no-skill system prompt; same user message/input/assertions/judge; per-side pass rates; delta/gain/regression at threshold boundaries; paired case passed = with passed && !regression; errors from either side; paired + runs N; default options still single-run.
- `TestE11_Eval_AssertionHygiene`: counts/statuses always_pass, always_fail, mixed, unverifiable across runs and paired sides; manifest/assertion ordering; no assertions -> empty; errors count for unevaluated assertions; summary counts/pass rates/duration/usage.

**Implementation:** extend `EvalOptions`, result models, per-case run execution helpers, paired without-skill execution, summary/hygiene aggregation; preserve existing single-run behavior.

### Task P2-B — Eval CLI flags and extended output (E7.5, E8.4/E8.7, E9–E11)

**Tests first (`internal/cli/run_test.go`, must fail before implementation):**
- `TestE9_Eval_RepeatTrialsCLI`: `--runs N`, `--pass-threshold T` validation (0/negative/non-integer runs, threshold <=0/>1/non-numeric exit 2); exit 0/1/3 with thresholds; extended human lines `(passed/total runs)`; extended JSON `pass_rate`, `runs`, `summary`, `assertion_hygiene`; default single-run JSON/human unchanged.
- `TestE10_Eval_PairedCLI`: `--paired` exit 0 no regression, exit 1 failure/regression, exit 3 error precedence; paired JSON `without_skill`/`delta`/`regression`/`gain` and summary paired; paired human lines `(with w/N, without wo/N[, regression])`; `--paired --runs N`; flags order-independent.
- `TestE11_Eval_AssertionHygieneCLI`: extended JSON hygiene statuses/counts and human hygiene summary line; no hygiene line/field in default mode.
- Update help tests to include `--runs`, `--pass-threshold`, `--paired`; keep other commands unchanged.

**Implementation:** add eval-local flags, validation, pass options to `skill.Eval`, extend `writeEvalJSON`/`writeEvalHuman` only for extended modes, preserve pre-case `{"results":[]}`.

### Task P2-C — Docs and verification

- Update `README.md` with `--runs`, `--pass-threshold`, `--paired`, extended JSON/human output, summary and assertion hygiene schemas, exit semantics.
- Mark Phase 2 items complete in `NOTES.md`.
- Update `docs/spec/audit-log.md` with approvals, TDD evidence, inventory, verification, measurements.

**Verification commands:**
- `mise exec -- go test ./...`
- `mise exec -- go vet ./...`
- `mise exec -- go build ./...`
- `mise exec -- golangci-lint run`
- `mise run test && mise run lint && mise run build`
- `git status --porcelain`

---

## Follow-up 9 — Research-guided Phase 3

**Scope:** implement Phase 3 from `NOTES.md`: separate `trigger` command, optional eval verification scripts behind `--allow-verify-scripts`, and separate `compare` command with blind A/B judging. Existing commands/default outputs remain unchanged except documented new flags/fields.

**Declared file scope:**
- `internal/skill/trigger.go` (new)
- `internal/skill/trigger_test.go` (new)
- `internal/skill/compare.go` (new)
- `internal/skill/compare_test.go` (new)
- `internal/skill/eval.go`
- `internal/skill/eval_test.go`
- `internal/cli/run.go`
- `internal/cli/run_test.go`
- `README.md`
- `NOTES.md`
- `docs/spec/{behavioral-spec,clarification-log,context-map,plan,audit-log}.md`

### Task P3-A — Trigger core (T1–T3, AC57)

**Tests first (`internal/skill/trigger_test.go`, must fail before implementation):**
- `TestT1_Trigger_PrerequisitesAndManifest`: missing/non-dir/unparseable skill; field errors tolerated; default `evals/triggers.json`; `--evals` override; missing/invalid manifest; strict schema (`cases`, unique non-empty id, query, bool should_trigger, split train/validation, unknown fields); no provider calls on manifest errors.
- `TestT2_Trigger_RequestAndResponse`: metadata-only system/user payload (name/description/query, no body/references/scripts/path), request shape/auth/timeout; runs N; response strict JSON `trigger` bool + non-empty `reason`; provider/schema errors become run errors; usage/duration capture.
- `TestT3_Trigger_ScoringAndSummary`: positive >= T / negative < T boundaries, default 0.5, custom threshold, run errors -> case error/exit precedence; rates, positive/negative counts, splits train/validation/unsplit ordering; error input yields no runs.

**Implementation:** `internal/skill/trigger.go` reusing shared provider/parser helpers; result model and summary computation.

### Task P3-B — Trigger CLI and output (T4, AC57)

**Tests first (`internal/cli/run_test.go`, must fail before implementation):**
- `TestT4_Trigger_CLI`: exit codes 0/1/2/3; `--evals`, `--runs`, `--pass-threshold` validation; JSON schema/rates/splits/arrays; human format/color/quiet; help/root/concise help; missing/extra args usage; flags order-independent; other commands unchanged.

**Implementation:** add `trigger` command, flags/config, dedicated JSON/human renderers, help updates.

### Task P3-C — Optional verification scripts (X1–X2, AC58)

**Tests first (`internal/skill/eval_test.go` and `internal/cli/run_test.go`, must fail before implementation):**
- Manifest `verify` schema validation; missing `--allow-verify-scripts` -> exit 2 before provider calls; no verify -> unchanged.
- Execution: no shell argv, cwd skill root, stdin raw output, `SKILLVET_CASE_ID` env, stdout/stderr capture/truncation, exit 0 pass / nonzero fail / start-or-timeout error exit 3; pass combination with assertions/judge; failure reason `verify failed: exit code <N>`; runs/paired verify per run/side; JSON `verify` field present when run/omitted otherwise; help includes flag.

**Implementation:** add `AllowVerifyScripts` option, manifest `verify` parsing, verification execution/result model, run pass/reason integration, CLI flag and JSON/human support.

### Task P3-D — Compare core and CLI (M1–M5, AC59)

**Tests first (`internal/skill/compare_test.go`, `internal/cli/run_test.go`, must fail before implementation):**
- Prerequisites/manifest/default path/input files/verify ignored; execution current then baseline with own bundles; deterministic assertions side results; provider errors.
- Blind judge: parity labels A/B, payload has no version identity/names/paths, strict schema winner/reason/evidence, mapping to current/baseline/tie, errors.
- JSON/human/summary/exit codes/pre-case JSON; `--evals`, `--judge-model`, provider flags; help/root/concise help; missing/extra args; flags order-independent; other commands unchanged.

**Implementation:** `internal/skill/compare.go` + CLI `compare` command, renderers, help updates.

### Task P3-E — Docs and verification

- Update `README.md` with trigger/verify/compare usage, flags, manifest schemas, output schemas, security warnings for verification scripts, exit codes.
- Mark Phase 3 items complete in `NOTES.md`.
- Update `docs/spec/audit-log.md` with approvals, TDD evidence, inventory, verification, measurements.

**Verification commands:**
- `mise exec -- go test ./...`
- `mise exec -- go vet ./...`
- `mise exec -- go build ./...`
- `mise exec -- golangci-lint run`
- `mise run test && mise run lint && mise run build`
- `git status --porcelain`

---

## Follow-up 10 — LLM request customization core (Phase 1)

**Scope:** implement the clarified library-core Phase 1 only: add a shared provider-neutral customization value; apply custom headers and request-body extensions at every existing `postChatCompletion` call; support global defaults plus exact-model overrides; reject reserved fields and sensitive headers before provider calls. No CLI flags, env/config loading, cache-key changes, Pi import, output/exit changes, or provider-specific behavior.

**Declared file scope:**
- `internal/skill/llm.go`
- `internal/skill/llm_test.go` (new; package-internal merge/validation tests if needed)
- `internal/skill/review.go`
- `internal/skill/review_test.go`
- `internal/skill/eval.go`
- `internal/skill/eval_test.go`
- `internal/skill/trigger.go`
- `internal/skill/trigger_test.go`
- `internal/skill/compare.go`
- `internal/skill/compare_test.go`
- `NOTES.md` (mark Phase 1 complete after verification)
- `docs/spec/{behavioral-spec,clarification-log,context-map,plan,audit-log}.md`

### Task P10-A — Customization model, validation, and merge semantics (LC1–LC6, AC60–AC63)

**Tests first (`internal/skill/llm_test.go` or behavioral tests through a command helper, must fail before implementation):**
- Effective headers: global only, model override, global/model merge, case-insensitive reserved/sensitive checks, duplicate-case conflict, invalid empty/token/CR-LF text, deterministic error text.
- Effective request: global only, model override, nested object deep merge, array/scalar replacement, null ordinary value, nested same-name fields allowed, top-level reserved `model`/`messages`/`temperature`/`stream` rejected, deterministic error text.
- Exact model selection and no mutation of the supplied customization value.

**Implementation:** add shared customization types and a resolve/validate helper in `llm.go`; keep it provider-neutral and deterministic.

### Task P10-B — Wire customization into all provider calls (LC1–LC6, AC60–AC63)

**Tests first (must fail before implementation):**
- `internal/skill/review_test.go`: custom header and nested body fields appear in review request; reserved header/field prevents provider call; default review remains unchanged.
- `internal/skill/eval_test.go`: execution uses `Model` override, judge uses `JudgeModel` override, global applies to both; invalid customization aborts before provider calls; default unchanged.
- `internal/skill/trigger_test.go`: request customization and validation boundary; default unchanged.
- `internal/skill/compare_test.go`: both sides use execution-model settings; judge uses judge-model settings; shared global settings apply symmetrically; invalid customization aborts before calls; default unchanged.

**Implementation:** add the customization field to each command option struct, validate once before prerequisites/provider calls, pass resolved headers/body to `chatOptions`, and extend `postChatCompletion` request assembly.

### Task P10-C — Regression and documentation verification (LC7, AC64)

**Checks:** full tests, vet, build, golangci-lint, `git status --porcelain`; confirm no CLI test/help/output changes and non-LLM commands unchanged. Update `NOTES.md` Phase 1 checkbox and `docs/spec/audit-log.md` with approvals, TDD evidence, inventory, requirements evidence, verification, and measurements.

---

## Follow-up 11 — LLM configuration and cache isolation (Phase 2)

**Scope:** LC8–LC13, AC65–AC68. Declared files: `internal/cli/{run.go,run_test.go,llm_config.go,llm_config_test.go}`, `internal/skill/{llm.go,llm_test.go,review.go,review_test.go}`, `README.md`, `NOTES.md`, `.agents/skills/skillvet/{SKILL.md,references/commands.md,evals/evals.json}` as needed, and `docs/spec/*.md`. New files are limited to the config and tests listed. Untracked research and idea-skill files are outside scope.

1. **P11-A: Config parsing, interpolation, precedence (LC8–LC11 / AC65–AC66).** First add tests proving strict schema, duplicate keys, preserved JSON numbers, missing files, all precedence levels, timeout, secret-safe diagnostics, interpolation and case-insensitive model headers. Run to demonstrate failure. Implement shared parser/resolver and header precedence fix; run focused tests and lint.
2. **P11-B: CLI wiring and security (LC8–LC11, LC13 / AC65–AC66, AC68).** First add fake-provider CLI tests for all four commands, execution/judge selection, error codes/JSON, help, and provider error echoes; demonstrate failure. Wire local flags, config/env precedence and safe errors; retain non-LLM isolation. Update existing tests only where the approved HTTP error text changes. Run focused tests and lint.
3. **P11-C: Review cache (LC12 / AC67).** First add cache tests for old-key isolation, canonical equivalence, effective headers/body, model selection, API-key exclusion and `--no-cache`; demonstrate failure. Implement versioned key based on effective settings and run focused tests.
4. **P11-D: Documentation and verification (LC8–LC13).** Add docs and usage-skill coverage, mark Phase 2 complete, and record approvals/test-first evidence and inventory in the audit log. Run `mise exec -- go test -count=1 ./...`, `go vet ./...`, `go build ./...`, `golangci-lint run`, `mise run test`, `mise run lint`, `mise run build`, `git diff --check`, and `git status --porcelain`. Inspect changes against declared scope; do not claim an independent reviewer if unavailable.


**Verification commands:**
- `mise exec -- go test ./...`
- `mise exec -- go vet ./...`
- `mise exec -- go build ./...`
- `mise exec -- golangci-lint run`
- `mise run test && mise run lint && mise run build`
- `git status --porcelain`

---

## Follow-up 12 — Thinking level support (Phase 4, Pi runtime skipped)

**Scope:** implement TL1–TL5 / AC69–AC72 only. No Pi importer, `--from-pi`/`--pi-models`, `~/.pi` reading, provider-specific thinking fields, or implicit default level.

**Declared file scope:** `internal/skill/{llm.go,llm_test.go,review_test.go,eval_test.go,trigger_test.go,compare_test.go}`, `internal/cli/{llm_config.go,llm_config_test.go,run.go,run_test.go}`, `README.md`, `NOTES.md`, `.agents/skills/skillvet/{SKILL.md,references/llm-config.md,references/commands.md,evals/evals.json}`, and `docs/spec/{behavioral-spec,clarification-log,context-map,intent-brief,plan,audit-log}.md`.

### Task P12-A — Core thinking overlays (TL2–TL3, AC70–AC71)

**Tests first (`internal/skill/llm_test.go`, must fail before implementation):** allowed-level validation; unknown/non-lowercase levels rejected; global/model level map validation including reserved fields and unused entries; merge order global base → model base → global level → model level; nested object/array/scalar/null precedence; selected level with no overlay/no level leaves base unchanged; no caller mutation; cache-key effect via existing effective request tests.

**Implementation:** extend `LLMRequestCustomization`/`LLMModelRequestCustomization` with thinking level and overlay maps; validate all levels/overlays before requests; extend `resolveLLMRequestCustomization` with deterministic overlay application.

### Task P12-B — Config and CLI surface (TL1–TL5, AC69–AC72)

**Tests first (`internal/cli/llm_config_test.go`, `internal/cli/run_test.go`, command skill tests):** strict JSON parsing for `thinkingLevel`/`thinkingLevels`/model `thinkingLevels`; validation errors and no provider calls; flag/env/config precedence and invalid level exit `2`; `--thinking-level`/env help; all four commands receive global/model overlays on execution and judge/side calls; review cache miss on effective request change and hit on unchanged; unset behavior and non-LLM commands unchanged.

**Implementation:** parse and resolve thinking fields in `llm_config.go`; add `--thinking-level` and help env text to all four commands in `run.go`; pass selected customization to skill options; keep config error JSON/exit contracts; ensure review cache key uses effective request.

### Task P12-C — Documentation and verification

- Update README, NOTES Phase 4 scope/check-implementation state, skill docs/reference/eval case, and audit log with approvals, TDD evidence, inventory, verification, and measurements.
- Run `mise exec -- go test -count=1 ./...`, `go vet ./...`, `go build ./...`, `golangci-lint run`, `mise run test`, `mise run lint`, `mise run build`, skill validate/lint/eval, `git diff --check`, and `git status --porcelain`.
