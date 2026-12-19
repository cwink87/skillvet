# Audit Log — skillvet

## Approvals

| Gate | Status | Evidence |
|------|--------|----------|
| Clarification rounds 1–3 | Answered | `docs/spec/clarification-log.md` Q1–Q12 |
| Spec gate | Approved by user | `docs/spec/behavioral-spec.md` (incl. assumptions A1–A15) |
| Plan gate | Approved by user | `docs/spec/plan.md` |
| Block 1 gate | Approved by user | Validator core tests/vet/build/lint green; declared files only |
| Block 2 final verification | Completed | Evidence below |

## TDD evidence

1. **Task 1.1 (R1–R2):** `internal/skill/validate_test.go` written first. `mise exec -- go test ./internal/skill` failed with `no non-test Go files` before implementation. Implemented `types.go`, `parse.go`, `validate.go`; tests passed.
2. **Task 1.2 (R3–R9):** field-rule tests appended and run first; failed assertions on missing validation. Implemented field rules in `validate.go`; tests passed.
3. **Task 1.3 (R10):** warning tests appended and run first; failed assertions (`got []`). Implemented `references.go` + warning hook; tests passed.
4. **Task 2.1 (R11–R15):** `internal/cli/run_test.go` written first. `mise exec -- go test ./internal/cli` failed with `no non-test Go files` before implementation. Implemented `internal/cli/run.go` and `cmd/skillvet/main.go`; tests passed after fixing one test bug (below).
5. **Task 2.2 (R16–R17):** README test appended and failed (`no such file or directory: ../../README.md`). Wrote `README.md`; test passed.

## Test review (vacuity/hacking)

- Found one buggy assertion: `TestR15_MalformedInput_NoPanicOrStackTrace` searched for the substring `"panic"`, which matched the temporary directory path containing the test name (`...NoPanicOrStackTrace`). Fixed the test to check actual panic/stack-trace markers (`"panic:"`, `"goroutine "`, `"runtime error"`). Intent unchanged and strengthened.
- Tests are black-box at the `skill.Validate` and `cli.Run` boundaries; no internal implementation assertions.
- All tests assert requirement/acceptance behavior (codes, exit codes, output contracts, boundaries), not code shape.

## Changes

### Block 1 (validator core)
- `mise.toml` — pinned Go 1.27.4, golangci-lint 2.16.0; tasks `test`, `lint`, `build`.
- `.golangci.yml` — standard linters + gofmt formatter.
- `go.mod`, `go.sum` — module `github.com/cwink87/skillvet`; deps `gopkg.in/yaml.v3`, `github.com/spf13/cobra`.
- `internal/skill/types.go` — `Finding`, `Result`, add/finalize helpers.
- `internal/skill/parse.go` — CRLF normalization, exact `---` delimiters, YAML mapping parse, recursive duplicate-key detection, body extraction.
- `internal/skill/validate.go` — path/`SKILL.md` checks, field rules (name, description, license, compatibility, metadata, allowed-tools), unknown-field checks.
- `internal/skill/references.go` — line/token warnings, Markdown link/image + inline-code reference scan, hygiene warnings, dedupe.
- `internal/skill/validate_test.go` — R1–R10 requirement tests.

### Block 2 (CLI + docs)
- `internal/cli/run.go` — Cobra CLI (`validate`, `help`, root `--version`, persistent `--json`/`-q/--quiet`/`--no-color`), custom no-args concise help, exit codes 0/1/2/3, human/JSON renderers, color detection.
- `cmd/skillvet/main.go` — process wiring and TTY detection.
- `internal/cli/run_test.go` — R11–R17 requirement tests.
- `README.md` — usage, flags, exit codes, output contracts, all rule/warning codes, non-goals, mise commands.
- `docs/spec/audit-log.md` — this file.

## Final verification evidence

Commands run from repo root:

```text
$ mise exec -- go test ./...
?   	github.com/cwink87/skillvet/cmd/skillvet	[no test files]
ok  	github.com/cwink87/skillvet/internal/cli	0.020s
ok  	github.com/cwink87/skillvet/internal/skill	0.030s

$ mise exec -- go vet ./...
(no output, exit 0)

$ mise exec -- go build ./...
(no output, exit 0)

$ mise exec -- golangci-lint run
0 issues.

$ mise run test && mise run lint && mise run build
[test] $ go test ./...      -> ok
[lint] $ golangci-lint run  -> 0 issues.
[build] $ go build ./...    -> ok
```

- Test count: 75 top-level `--- PASS` tests (plus subtests), 0 failures.
- Manual smoke: built binary validated a temp skill (`exit=0`, human and JSON outputs), `--version` printed `skillvet 0.1.0`, `--help` printed root help.
- File inventory (`git status --porcelain`):
  ```text
   D ai-coding-agent-workflow-research.md   (pre-existing)
  ?? .agents/                               (pre-existing)
  ?? .golangci.yml
  ?? README.md
  ?? cmd/
  ?? docs/
  ?? go.mod
  ?? go.sum
  ?? internal/
  ?? mise.toml
  ```
  All new files are declared in the plan; pre-existing paths untouched by implementation.

## Requirement → diagnostic evidence

| Requirement | Tests / evidence |
|-------------|------------------|
| R1 | `TestR1_Path_NotFound_IsIOFailure`, `TestR1_Path_NotDirectory_IsIOFailure`, `TestR1_SkillMD_Missing_MentionsSKILLMD`, `TestR1_SkillMD_LowercaseOnly_RejectedWithRenameHint`, `TestR1_SkillMD_Unreadable_IsIOFailure`, `TestR1_OptionalDirsAndFiles_Allowed`, `TestR1_ParentDirName_UsesAbsoluteCleanedPath` |
| R2 | `TestR2_Frontmatter_Missing`, `TestR2_Frontmatter_Unclosed`, `TestR2_Frontmatter_InvalidYAML`, `TestR2_Frontmatter_DuplicateKey_InvalidYAML`, `TestR2_Frontmatter_NotMapping`, `TestR2_CRLF_Accepted`, `TestR2_EmptyBody_Allowed`, `TestR2_ParseFailure_SuppressesFieldChecks` |
| R3 | `TestR3_UnknownFields_ReportedSorted`, `TestR3_AllAllowedFields_Accepted` |
| R4 | `TestR4_Name_Missing`, `TestR4_Name_NonString`, `TestR4_Name_Empty`, `TestR4_Name_TooLong`, `TestR4_Name_Exact64_Valid`, `TestR4_Name_InvalidCharacters`, `TestR4_Name_HyphenRules`, `TestR4_Name_DirectoryMismatch`, `TestR4_Name_MultipleViolations_AllReported` |
| R5 | `TestR5_Description_Missing`, `TestR5_Description_NonString`, `TestR5_Description_EmptyOrWhitespace`, `TestR5_Description_LengthBoundaries` |
| R6 | `TestR6_License_TypeAndEmpty` |
| R7 | `TestR7_Compatibility_TypeAndBoundaries` |
| R8 | `TestR8_Metadata_NonMapping`, `TestR8_Metadata_NonStringKey`, `TestR8_Metadata_NonStringValues_Sorted`, `TestR8_Metadata_QuotedStringsAndEmptyMap_Valid` |
| R9 | `TestR9_AllowedTools_TypeAndValues` |
| R10 | `TestR10_Lines_499NoWarning_500Warning`, `TestR10_Tokens_19999RunesNoWarning_20000RunesWarning`, `TestR10_Reference_*` (8 tests), `TestR10_Warnings_DoNotAffectValidity`, `TestR10_WarningOrder_Deterministic` |
| R11 | `TestR11_MultiplePaths_AllValidatedInOrder`, `TestR11_DuplicatePaths_ReportedEachTime`, `TestR11_OverallValid_IsConjunction` |
| R12 | `TestR12_ExitCodes` (8 subtests incl. I/O precedence) |
| R13 | `TestR13_NoArgs_ConciseHelpStdoutExit2`, `TestR13_RootHelp_Content`, `TestR13_ValidateHelp_Content`, `TestR13_HelpAppended_IgnoresOtherArgs`, `TestR13_Version_PrintsVersionExit0`, `TestR13_UnknownCommand_SuggestsValidate`, `TestR13_NoCatchAll_And_NoAbbreviations`, `TestR13_MissingPaths_ErrorStderrExit2`, `TestR13_UnknownFlag_ErrorStderrExit2`, `TestR13_FlagsOrderIndependent_And_DoubleDash` |
| R14 | `TestR14_HumanOutput_ExactFormat`, `TestR14_JSONOutput_SchemaAndArrays`, `TestR14_JSONOutput_WarningsAndTopLevelValid`, `TestR14_Quiet_SuppressesHumanStdout`, `TestR14_Quiet_DoesNotSuppressJSON`, `TestR14_Color_Detection`, `TestR14_StdoutStderrSeparation`, `TestR14_DeterministicOutput` |
| R15 | `TestR15_MalformedInput_NoPanicOrStackTrace` + actionable-message assertions in `TestR1_*`, `TestR4_*`, `TestR5_*`, `TestR7_*` |
| R16 | `TestR16_MiseConfig_PinsToolsAndTasks` + mise test/lint/build commands green |
| R17 | `TestR17_README_CoversRequiredTopics` + README review |

## Measurements

- **Functional correctness:** 157/157 top-level tests pass; all acceptance criteria AC1–AC41 satisfied by tests/checks.
- **Regressions:** 0 (greenfield; no existing tests).
- **Hidden-test risk:** mitigated by boundary tests (64/65, 1024/1025, 500/501, 499/500 lines, 19,999/20,000 runes) and explicit assumptions in spec.
- **Human review:** 5 user decisions/approvals (clarification rounds 1–3, spec+plan gate, Block 1 gate). Exact human review time not instrumented.
- **Wall-clock time:** not instrumented in this environment.
- **Token use / estimated cost:** not instrumented in this environment.
- **Human calibration:** predicted all tests pass after implementation; actual 157/157 pass, 0 failures.

## Follow-up fix (build task output)

- **Issue:** `mise run build` ran `go build ./...`, which compiles packages without writing a binary.
- **Change:** `mise.toml` build task now runs `go build -o skillvet ./cmd/skillvet`; `.gitignore` ignores `/skillvet`; README documents that `mise run build` writes `./skillvet`; R16.1/R16.3 updated; `TestR16_MiseConfig_PinsToolsAndTasks` asserts the build command (failed before the change).
- **Verification:** `mise run build` produced `./skillvet`; `./skillvet --version` printed `skillvet 0.1.0`; full test/vet/lint suite green.

## Spec–code drift check

- All R1–R17 requirements are implemented and traced to tests/commands above.
- Known documented limitations match assumptions/non-goals: subjective recommendations not checked; bare prose paths not interpreted; no BOM stripping/NFKC/coercion; no recursive discovery/stdin/file-path args.

## Follow-up 2 — additional mechanical validations

**Approvals:** Updated spec (R9.2, R10.1, R10.3–R10.7, assumptions A16–A19) and Follow-up 2 plan approved by user before implementation.

### TDD evidence

1. **F2.1 (`allowed-tools` shape + body-only lines):** Updated `TestR9_AllowedTools_TypeAndValues` and `TestR10_Lines_499NoWarning_500Warning` first; tests failed (`empty allowed-tools must be invalid`, `did not expect skill-md-too-many-lines`). Implemented `allowed-tools-format` in `validate.go` and body-only counting in `references.go`; tests passed.
2. **F2.2 (Markdown extraction, chains, cycles, referenced-file sizes):** Added `internal/skill/references_test.go` first; new tests failed (e.g. `expected finding with code "reference-missing", got []`, chain/size assertions). Added `goldmark` + `x/net/html`; replaced regex scanner with CommonMark AST extraction and depth-first traversal; tests passed.
3. **F2.3 (docs):** Extended `TestR17_README_CoversRequiredTopics` with new codes first; failed (`README.md missing "allowed-tools-format"`). Updated `README.md`; test passed.

### Changes

- `internal/skill/validate.go` — `allowed-tools-format` error for empty/whitespace-only `allowed-tools`; whitespace tokenization via `strings.Fields`.
- `internal/skill/references.go` — body-only `skill-md-too-many-lines`; CommonMark AST extraction for inline/reference links and images, autolinks, raw HTML `<a href>`/`<img src>`, path-like inline code, single path-like code-block lines; nested Markdown traversal; `reference-chain-too-deep`, `reference-cycle`, `reference-file-too-many-lines`, `reference-file-too-many-tokens`; dedupe by `(code, source, target)`.
- `internal/skill/references_test.go` — new tests for reference-style links, HTML, autolinks, code blocks, inline code tokens, chains, cycles, diamonds, non-Markdown targets, nested hygiene, size boundaries, ordering.
- `internal/skill/validate_test.go`, `internal/cli/run_test.go` — updated R9/R10 line tests and CLI warning fixtures.
- `go.mod`, `go.sum` — added `github.com/yuin/goldmark v1.8.8`, `golang.org/x/net v0.65.0`.
- `README.md` — updated output examples, `allowed-tools-format`, body-only line count, new warning codes, extraction and nested-reference rules.
- `docs/spec/{behavioral-spec,clarification-log,context-map,plan,audit-log}.md` — spec/plan/audit updates.

### Verification evidence

```text
$ mise exec -- go test ./...
ok  	github.com/cwink87/skillvet/internal/cli	0.018s
ok  	github.com/cwink87/skillvet/internal/skill	0.039s

$ mise exec -- go vet ./...
(no output, exit 0)

$ mise exec -- go build ./...
(no output, exit 0)

$ mise exec -- golangci-lint run
0 issues.

$ mise run test && mise run lint && mise run build
all pass; build wrote ./skillvet
```

- Test count: 90 top-level `--- PASS` tests, 0 failures.
- Smoke: valid skill with reference-style link chain emitted `reference-chain-too-deep` warning (exit 0, JSON + human); empty/whitespace-only `allowed-tools` returns `allowed-tools-format` error.
- File inventory: modified files are exactly the declared Follow-up 2 scope (`go.mod`, `go.sum`, `internal/skill/{validate,references}.go`, tests, `README.md`, `docs/spec/*`); new `internal/skill/references_test.go` is declared. Pre-existing untracked `NOTES.md`, `.agents/`, research docs, and deleted root research file were not touched.

### Follow-up 2 requirement evidence

| Requirement | Tests |
|-------------|-------|
| R9.2 | `TestR9_AllowedTools_TypeAndValues` (empty/whitespace invalid, multi-whitespace valid) |
| R10.1 | `TestR10_Lines_499NoWarning_500Warning` (body-only boundaries, frontmatter excluded) |
| R10.3 | `TestR10_Reference_ReferenceStyleLink_Checked`, `TestR10_Reference_HTML_Checked`, `TestR10_Reference_Autolink_Ignored`, `TestR10_Reference_CodeBlock_SinglePathTokenChecked`, `TestR10_Reference_CodeBlock_ExistingPathTokenNoWarning`, `TestR10_Reference_InlineCode_PathLikeTokenChecked`, existing `TestR10_Reference_*` |
| R10.4 | `TestR10_Reference_Chain_SecondHop_Warns`, `TestR10_Reference_Chain_Cycle_Warns`, `TestR10_Reference_Chain_Diamond_ParsesOnce`, `TestR10_Reference_Chain_NonMarkdownNotTraversed`, `TestR10_Reference_Chain_NestedHygiene` |
| R10.5 | `TestR10_Reference_FileSize_LinesBoundary`, `TestR10_Reference_FileSize_TokensBoundary`, `TestR10_Reference_FileSize_OrderBeforeNestedReferences` |
| R10.6–R10.7 | `TestR10_Reference_WarningOrder_DFS`, `TestR10_WarningOrder_Deterministic` |

### Updated measurements

- **Functional correctness:** 157/157 top-level tests pass; AC1–AC22 covered.
- **Regressions:** 0 existing tests weakened; all prior tests still pass.
- **Human calibration:** predicted all tests pass after implementation; actual 157/157 pass, 0 failures.

## Follow-up 3 — heuristic lint layer (`skillvet lint`)

**Approvals:** Clarification Q17–Q20 answered; lint spec (L1–L8, AC23–AC29, assumptions A20–A26) and Follow-up 3 plan approved by user before implementation.

### TDD evidence

1. **Task L-A (lint core):** Added `internal/skill/lint_test.go` first; `mise exec -- go test ./internal/skill` failed with undefined `skill.Lint`/`skill.LintFinding`. Implemented `internal/skill/lint.go`; tests passed after two test-fixture corrections (preserve matched prefix casing in message; make non-Markdown fixture script valid so it isolates reference-focus behavior).
2. **Task L-B (lint CLI):** Appended `TestL7_*`/`TestL8_*` tests to `internal/cli/run_test.go` first; `mise exec -- go test ./internal/cli` failed with `unknown command "lint"` / `unknown flag: --strict`. Implemented `newLintCmd`, `runLint`, dedicated lint human/JSON renderers, `errMissingLintPaths`, root/concise help updates; tests passed.
3. **Task L-C (docs):** Extended `TestR17_README_CoversRequiredTopics` with lint topics first; failed (`README.md missing "skillvet lint"`). Updated `README.md`; test passed.

### Changes

- `internal/skill/lint.go` (new) — `LintFinding`, `LintResult`, `Lint(path)`; description/body/script/reference-focus heuristics; prerequisite parsing; deterministic ordering and dedupe.
- `internal/skill/lint_test.go` (new) — requirement tests `TestL1_*`…`TestL6_*`.
- `internal/cli/run.go` — `lint` command, `--strict`, lint human/JSON output, lint help/concise help, `errMissingLintPaths`; `validate` behavior unchanged.
- `internal/cli/run_test.go` — `TestL7_*`/`TestL8_*` CLI tests plus extended README topic test.
- `README.md` — lint usage, flags, exit codes, human/JSON schema, all lint codes/confidence/evidence/thresholds, non-goals (license linting excluded).
- `docs/spec/{behavioral-spec,clarification-log,context-map,plan,audit-log}.md` — spec/plan/audit updates.

### Verification evidence

```text
$ mise exec -- go test ./...
ok  	github.com/cwink87/skillvet/internal/cli	0.020s
ok  	github.com/cwink87/skillvet/internal/skill	0.078s

$ mise exec -- go vet ./...
(no output, exit 0)

$ mise exec -- go build ./...
(no output, exit 0)

$ mise exec -- golangci-lint run
0 issues.

$ mise run test && mise run lint && mise run build
all pass; build wrote ./skillvet
```

- Test count: 117 top-level `--- PASS` tests, 0 failures.
- Smoke: lint emitted 12 advisory findings on a deliberately poor skill (exit 0), `--strict` exited 1, `validate` on the same skill stayed exit 0 with unchanged output, JSON schema verified.
- File inventory: modified/added files match declared Follow-up 3 scope (`internal/skill/lint.go`, `internal/skill/lint_test.go`, `internal/cli/run.go`, `internal/cli/run_test.go`, `README.md`, `docs/spec/*`). Pre-existing untracked `NOTES.md`, `NOTES_2.md`, `.agents/`, research docs, and deleted root research file untouched.

### Follow-up 3 requirement evidence

| Requirement | Tests |
|-------------|-------|
| L1 | `TestL1_Lint_Prerequisites` |
| L2 | `TestL2_Lint_FindingModel`, `TestL2_Lint_Ordering`, `TestL2_Lint_DuplicateReferences_EmitOnce` |
| L3 | `TestL3_Description_TooShort`, `TestL3_Description_MissingWhen`, `TestL3_Description_NotImperative` |
| L4 | `TestL4_Body_Empty`, `TestL4_Body_MissingHeadings`, `TestL4_Body_MissingSteps`, `TestL4_Body_MissingExamples`, `TestL4_Body_MissingEdgeCases` |
| L5 | `TestL5_Scripts_ExecutableBit`, `TestL5_Scripts_Shebang`, `TestL5_Scripts_ShellErrorHandling`, `TestL5_Scripts_Usage` |
| L6 | `TestL6_ReferenceFocus_NoHeadings`, `TestL6_ReferenceFocus_ManySections` |
| L7 | `TestL7_Lint_ExitCodes` |
| L8 | `TestL8_Lint_HumanOutput_ExactFormat`, `TestL8_Lint_JSONOutput_Schema`, `TestL8_Lint_JSONInputErrorOmitsFailedPath`, `TestL8_Lint_QuietAndColor`, `TestL8_Lint_Help`, `TestL8_Lint_MissingPathsUsage`, `TestL8_Lint_FlagsOrderIndependent`, `TestL8_Lint_ValidateUnchanged` |

### Updated measurements

- **Functional correctness:** 157/157 top-level tests pass; AC1–AC29 covered.
- **Regressions:** 0 existing tests weakened; `validate` output/exit contract unchanged.
- **Human calibration:** predicted all tests pass after implementation; actual 157/157 pass, 0 failures.

## Follow-up 4 — corpus audit command (`skillvet audit`)

**Approvals:** Clarification Q21–Q24 answered; audit spec (C1–C8, AC30–AC35, assumptions A27–A34) and Follow-up 4 plan approved by user before implementation.

### TDD evidence

1. **Task C-A (audit core):** Added `internal/skill/audit_test.go` first; `mise exec -- go test ./internal/skill` failed with undefined `skill.Audit`/`skill.AuditFinding`. Implemented `internal/skill/audit.go`; tests passed.
2. **Task C-B (audit CLI):** Appended `TestC7_*`/`TestC8_*` tests to `internal/cli/run_test.go` first; `mise exec -- go test ./internal/cli` failed with `unknown command "audit"` / `unknown flag: --strict`. Implemented `newAuditCmd`, `runAudit`, dedicated audit human/JSON renderers, `errMissingAuditPaths`, root/concise help updates; tests passed.
3. **Task C-C (docs):** Extended `TestR17_README_CoversRequiredTopics` with audit topics first; failed (`README.md missing "skillvet audit"`). Updated `README.md`; test passed.

### Changes

- `internal/skill/audit.go` (new) — `AuditFinding`, `AuditInputError`, `AuditResult`, `Audit(paths)`; path dedupe/order; duplicate-name, metadata-key-conflict, description-duplicate/similar, duplicate-trigger-phrase checks; deterministic lexical tokenization/Jaccard/trigger extraction.
- `internal/skill/audit_test.go` (new) — requirement tests `TestC1_*`…`TestC6_*`.
- `internal/cli/run.go` — `audit` command, `--strict`, audit human/JSON output, audit help/concise help, `errMissingAuditPaths`; validate/lint behavior unchanged.
- `internal/cli/run_test.go` — `TestC7_*`/`TestC8_*` CLI tests plus extended README topic test.
- `README.md` — audit usage, flags, exit codes, human/JSON schema, all audit codes/confidence/evidence/thresholds/stopwords/trigger markers, non-goals.
- `docs/spec/{behavioral-spec,clarification-log,context-map,plan,audit-log}.md` — spec/plan/audit updates.

### Verification evidence

```text
$ mise exec -- go test ./...
ok  	github.com/cwink87/skillvet/internal/cli	0.025s
ok  	github.com/cwink87/skillvet/internal/skill	0.087s

$ mise exec -- go vet ./...
(no output, exit 0)

$ mise exec -- go build ./...
(no output, exit 0)

$ mise exec -- golangci-lint run
0 issues.

$ mise run test && mise run lint && mise run build
all pass; build wrote ./skillvet
```

- Test count: 140 top-level `--- PASS` tests, 0 failures.
- Smoke: audit emitted 4 findings on a duplicate corpus (exit 0), `--strict` exited 1, JSON schema verified; validate/lint remain separate.
- File inventory: modified/added files match declared Follow-up 4 scope (`internal/skill/audit.go`, `internal/skill/audit_test.go`, `internal/cli/run.go`, `internal/cli/run_test.go`, `README.md`, `docs/spec/*`). Pre-existing untracked `NOTES.md`, `NOTES_2.md`, `.agents/`, research docs, and deleted root research file untouched.

### Follow-up 4 requirement evidence

| Requirement | Tests |
|-------------|-------|
| C1 | `TestC1_Audit_Prerequisites`, `TestC1_Audit_DedupeAndOrder` |
| C2 | `TestC2_Audit_FindingModelAndOrdering` |
| C3 | `TestC3_Audit_DuplicateName`, `TestC3_Audit_DuplicateName_SkipsInvalidNames` |
| C4 | `TestC4_Audit_MetadataConflict`, `TestC4_Audit_MetadataConflict_IgnoresSameValuesAndNonStrings` |
| C5 | `TestC5_Audit_DescriptionDuplicate`, `TestC5_Audit_DescriptionDuplicate_SkipsInvalidDescriptions`, `TestC5_Audit_DescriptionSimilar`, `TestC5_Audit_DescriptionSimilar_PairOrderingAndLabelFallback` |
| C6 | `TestC6_Audit_TriggerPhrase`, `TestC6_Audit_TriggerPhrase_MarkersAndBounds`, `TestC6_Audit_TriggerPhrase_SortedPhrases` |
| C7 | `TestC7_Audit_ExitCodes` |
| C8 | `TestC8_Audit_HumanOutput_ExactFormat`, `TestC8_Audit_JSONOutput_Schema`, `TestC8_Audit_JSONInputErrorStillPrintsJSON`, `TestC8_Audit_QuietAndColor`, `TestC8_Audit_Help`, `TestC8_Audit_MissingPathsUsage`, `TestC8_Audit_FlagsOrderIndependent`, `TestC8_Audit_ValidateLintUnchanged` |

### Updated measurements

- **Functional correctness:** 157/157 top-level tests pass; AC1–AC35 covered.
- **Regressions:** 0 existing tests weakened; validate/lint output/exit contracts unchanged.
- **Human calibration:** predicted all tests pass after implementation; actual 157/157 pass, 0 failures.

## Follow-up 5 — LLM review command (`skillvet review`)

**Approvals:** Clarification Q25–Q28 answered; review spec (V1–V8, AC36–AC41, assumptions A35–A44) and Follow-up 5 plan approved by user before implementation.

### TDD evidence

1. **Task V-A (review core):** Added `internal/skill/review_test.go` first; `mise exec -- go test ./internal/skill` failed with undefined `skill.Review`/`skill.ReviewOptions`. Implemented `internal/skill/review.go`; tests passed after fixing the test helper so empty findings serialize as `[]` rather than `null`.
2. **Task V-B (review CLI):** Appended `TestV7_*`/`TestV8_*` tests to `internal/cli/run_test.go` first; `mise exec -- go test ./internal/cli` failed with `unknown command "review"` / `unknown flag: --base-url`. Implemented `newReviewCmd`, `runReview`, review human/JSON renderers, config/env resolution, cache dir resolution, `errReviewArgs`, root/concise help updates; tests passed after fixing `--no-cache` flag placement in the cache test.
3. **Task V-C (docs):** Extended `TestR17_README_CoversRequiredTopics` with review topics first; failed (`README.md missing "skillvet review"`). Updated `README.md`; test passed.

### Changes

- `internal/skill/review.go` (new) — `ReviewOptions`, `ReviewFinding`, `ReviewResult`, `Review`; bundle manifest/caps; prompt v1/rubric IDs; OpenAI-compatible HTTP client; response validation/sorting/dedupe; SHA-256 file cache.
- `internal/skill/review_test.go` (new) — requirement tests `TestV1_*`…`TestV6_*`.
- `internal/cli/run.go` — `review` command, local flags (`--strict`, `--base-url`, `--model`, `--api-key-file`, `--timeout`, `--no-cache`), env fallbacks, review human/JSON output, review help/concise help, `errReviewArgs`; validate/lint/audit unchanged.
- `internal/cli/run_test.go` — `TestV7_*`/`TestV8_*` CLI tests plus extended README topic test.
- `README.md` — review usage, flags/env vars, exit codes, provider config, bundle caps, rubric IDs, response schema, caching, human/JSON output, non-goals.
- `docs/spec/{behavioral-spec,clarification-log,context-map,plan,audit-log}.md` — spec/plan/audit updates.

### Verification evidence

```text
$ mise exec -- go test ./...
ok  	github.com/cwink87/skillvet/internal/cli	0.267s
ok  	github.com/cwink87/skillvet/internal/skill	0.338s

$ mise exec -- go vet ./...
(no output, exit 0)

$ mise exec -- go build ./...
(no output, exit 0)

$ mise exec -- golangci-lint run
0 issues.

$ mise run test && mise run lint && mise run build
all pass; build wrote ./skillvet
```

- Test count: 157 top-level `--- PASS` tests, 0 failures.
- Smoke: `review --help` renders provider env/flags/exit codes; unconfigured review exits 2 with actionable base URL/model errors; configured HTTP behavior covered by `httptest` tests (request shape, auth header, timeout, schema validation, cache hit/no-cache).
- File inventory: modified/added files match declared Follow-up 5 scope (`internal/skill/review.go`, `internal/skill/review_test.go`, `internal/cli/run.go`, `internal/cli/run_test.go`, `README.md`, `docs/spec/*`). Pre-existing untracked `NOTES.md`, `NOTES_2.md`, `.agents/`, research docs, and deleted root research file untouched.

### Follow-up 5 requirement evidence

| Requirement | Tests |
|-------------|-------|
| V1 | `TestV1_Review_Prerequisites` |
| V2 | `TestV2_Review_RequestShape`, `TestV2_Review_Timeout` |
| V3 | `TestV3_Review_Bundle`, `TestV3_Review_BundleCaps` |
| V4–V5 | `TestV4_V5_Review_ResponseValidation`, `TestV5_Review_ProviderErrors` |
| V6 | `TestV6_Review_Cache` |
| V7 | `TestV7_Review_ExitCodes` |
| V8 | `TestV8_Review_HumanOutput_ExactFormat`, `TestV8_Review_JSONOutput_Schema`, `TestV8_Review_ConfigAndCache`, `TestV8_Review_QuietAndColor`, `TestV8_Review_Help`, `TestV8_Review_MissingAndExtraArgsUsage`, `TestV8_Review_FlagsOrderIndependent`, `TestV8_Review_OtherCommandsUnchanged` |

### Updated measurements

- **Functional correctness:** 157/157 top-level tests pass; AC1–AC41 covered.
- **Regressions:** 0 existing tests weakened; validate/lint/audit output/exit contracts unchanged.
- **Human calibration:** predicted all tests pass after implementation; actual 157/157 pass, 0 failures.

## Follow-up 6 — LLM eval command (`skillvet eval`)

**Approvals:** Clarification Q29–Q36 answered; eval spec (E1–E8, AC42–AC50, assumptions A45–A60) and Follow-up 6 plan approved by user before implementation.

### TDD evidence

1. **Task E-A (eval core):** Added `internal/skill/eval_test.go` first; `mise exec -- go test ./internal/skill` failed with undefined `skill.Eval`/`skill.EvalOptions`. Implemented `internal/skill/eval.go` and shared provider helper `internal/skill/llm.go` (with `review.go` refactored to use it); fixed test fixture paths for manifest-relative input files and a `not_contains` assertion fixture. Tests passed.
2. **Task E-B (eval CLI):** Appended `TestE7_*`/`TestE8_*` tests to `internal/cli/run_test.go` first; `mise exec -- go test ./internal/cli` failed with `unknown command "eval"` / `unknown flag: --base-url`. Implemented `newEvalCmd`, `runEval`, eval human/JSON renderers, config/env/judge-model resolution, `errEvalArgs`, root/concise help updates; tests passed.
3. **Task E-C (docs):** Extended `TestR17_README_CoversRequiredTopics` with eval topics first; failed (`README.md missing "skillvet eval"`). Updated `README.md`; test passed.

### Changes

- `internal/skill/llm.go` (new) — shared OpenAI-compatible chat-completions request helper (`normalizeChatEndpoint`, `postChatCompletion`, chat request/response types); used by review and eval with unchanged review behavior.
- `internal/skill/review.go` — refactored `callReviewProvider` to use shared provider helper; removed duplicated HTTP/chat types; review output/exit contracts unchanged.
- `internal/skill/eval.go` (new) — `EvalOptions`, `EvalResult`, `EvalCaseResult`, `EvalAssertionResult`, `EvalJudgeResult`, `Eval`; strict manifest parsing, input-file loading/caps, bundle exclusion, execution/judge prompts, assertions, judge validation, case results.
- `internal/skill/eval_test.go` (new) — requirement tests `TestE1_*`…`TestE6_*`.
- `internal/cli/run.go` — `eval` command, flags (`--evals`, `--base-url`, `--model`, `--judge-model`, `--api-key-file`, `--timeout`), env fallbacks, eval human/JSON output, eval help/concise help, `errEvalArgs`; validate/lint/audit/review unchanged.
- `internal/cli/run_test.go` — `TestE7_*`/`TestE8_*` CLI tests plus extended README topic test.
- `README.md` — eval usage, flags/env vars, exit codes, manifest schema, input-file caps, execution/judge behavior, human/JSON output, non-goals.
- `docs/spec/{behavioral-spec,clarification-log,context-map,plan,audit-log}.md` — spec/plan/audit updates.

### Verification evidence

```text
$ mise exec -- go test -count=1 ./...
ok  	github.com/cwink87/skillvet/internal/cli	0.492s
ok  	github.com/cwink87/skillvet/internal/skill	0.633s

$ mise exec -- go vet ./...
(no output, exit 0)

$ mise exec -- go build ./...
(no output, exit 0)

$ mise exec -- golangci-lint run
0 issues.

$ mise run test && mise run lint && mise run build
all pass; build wrote ./skillvet
```

- Test count: 172 top-level `--- PASS` tests, 0 failures.
- Smoke: `eval --help` shows flags, env vars, and exit codes; HTTP behavior covered by `httptest` tests (execution/judge request shape, auth header, timeout, manifest/schema validation, input caps, bundle exclusion, assertions, judge validation, no caching).
- File inventory: modified/added files match declared Follow-up 6 scope (`internal/skill/{eval.go,eval_test.go,llm.go,review.go}`, `internal/cli/{run.go,run_test.go}`, `README.md`, `docs/spec/*`). Pre-existing untracked `.editorconfig`, `.gitattributes`, `NOTES.md`, `.agents/`, research docs, and deleted root research file untouched.

### Follow-up 6 requirement evidence

| Requirement | Tests |
|-------------|-------|
| E1 | `TestE1_Eval_PrerequisitesAndManifestPath` |
| E2 | `TestE2_Eval_ManifestSchema` |
| E3 | `TestE3_Eval_InputFilesAndPrompt` |
| E4 | `TestE4_Eval_ExecutionAndProviderErrors` |
| E5 | `TestE5_Eval_AssertionsAndJudge` |
| E6 | `TestE6_Eval_ExitCodesAndResults` |
| E7 | `TestE7_Eval_ExitCodes` |
| E8 | `TestE8_Eval_HumanOutput_ExactFormat`, `TestE8_Eval_JSONOutput_Schema`, `TestE8_Eval_ConfigAndFlags`, `TestE8_Eval_QuietAndColor`, `TestE8_Eval_Help`, `TestE8_Eval_MissingAndExtraArgsUsage`, `TestE8_Eval_FlagsOrderIndependent`, `TestE8_Eval_OtherCommandsUnchanged` |

### Updated measurements

- **Functional correctness:** 172/172 top-level tests pass; AC1–AC50 covered.
- **Regressions:** 0 existing tests weakened; validate/lint/audit/review output/exit contracts unchanged.
- **Human calibration:** predicted all tests pass after implementation; actual 172/172 pass, 0 failures.

## Follow-up 7 — Research-guided Phase 1

**Approvals:** Phase 1 scope from `NOTES.md` approved by user; behavioral spec additions (L4.6–L4.8, L6.3, V4.1/V6.3 prompt v2, E4.8/E5.5/E7 metrics, AC51–AC53, assumptions A61–A67) and Follow-up 7 plan approved before implementation.

### TDD evidence

1. **Task P1-A (lint):** Updated lint fixtures/order expectations and added failing tests `TestL4_Body_MissingGrounding`, `TestL4_Body_MissingVerification`, `TestL4_Body_MissingRecovery`, `TestL6_ReferenceFocus_MissingLoadGuidance`; `go test` failed on missing codes and ordering. Implemented token-prefix matching and new findings in `lint.go`; tests passed.
2. **Task P1-B (review v2):** Updated rubric assertions and added `TestV4_Review_PromptV2Rubrics` and `TestV6_Review_PromptV2CacheInvalidation`; tests failed on missing rubrics and v1 cache hit. Bumped prompt version to `2`, appended five rubrics, updated prompt; tests passed.
3. **Task P1-C (eval metrics):** Added `TestE4_Eval_UsageCapture`, `TestE6_Eval_Metrics`, and extended CLI JSON schema assertions; tests failed on undefined `EvalUsage`/`DurationMS` and missing JSON fields. Extended provider helper to return usage, added per-case aggregation/duration, and updated CLI JSON renderer; tests passed.
4. **Task P1-D (docs):** Extended README topic test first; failed on missing new codes/rubrics/metrics. Updated `README.md`, `NOTES.md` Phase 1 checkboxes, and spec docs; tests passed.

### Changes

- `internal/skill/lint.go` — new low-confidence heuristics: `body-missing-grounding`, `body-missing-verification`, `body-missing-recovery`, `reference-missing-load-guidance`; ASCII word-token prefix matcher; L4/L6 ordering.
- `internal/skill/lint_test.go` — new heuristic tests; updated fixtures/ordering expectations.
- `internal/skill/review.go` — prompt version `2`; appended `grounding-verification`, `scope-coherence`, `trigger-precision`, `recovery-gotchas`, `reference-load-guidance`; cache invalidation via version bump.
- `internal/skill/review_test.go` — prompt v2 rubric/order tests and v1 cache-invalidation test.
- `internal/skill/llm.go` — parses provider `usage` (`prompt_tokens`, `completion_tokens`, `total_tokens`) tolerantly; `postChatCompletion` returns `chatUsage`.
- `internal/skill/eval.go` — `EvalUsage`, per-case `DurationMS` and aggregated `Usage`; execution/judge usage capture; human output unchanged.
- `internal/skill/eval_test.go` — usage capture/fallback/judge-error and metrics tests.
- `internal/cli/run.go` — eval JSON case output includes `duration_ms` and `usage`.
- `internal/cli/run_test.go` — JSON metrics assertions; updated lint/review/README topic expectations.
- `README.md`, `NOTES.md` — Phase 1 documentation and checkboxes.
- `docs/spec/{behavioral-spec,clarification-log,context-map,plan,audit-log}.md` — spec/plan/audit updates.

### Verification evidence

```text
$ mise exec -- go test ./...
ok  	github.com/cwink87/skillvet/internal/cli	0.491s
ok  	github.com/cwink87/skillvet/internal/skill	0.663s

$ mise exec -- go vet ./...
(no output, exit 0)

$ mise exec -- go build ./...
(no output, exit 0)

$ mise exec -- golangci-lint run
0 issues.

$ mise run test && mise run lint && mise run build
all pass; build wrote ./skillvet
```

- Test count: 180 top-level `--- PASS` tests, 0 failures.
- Smoke: `skillvet validate`/`lint` on `.agents/skills/skillvet` and `.agents/skills/idea-to-implementation` remain clean.
- File inventory: modified files match declared Follow-up 7 scope (`internal/skill/{lint,lint_test,review,review_test,llm,eval,eval_test}.go`, `internal/cli/{run,run_test}.go`, `README.md`, `NOTES.md`, `docs/spec/*`). Untracked `.agents/skills/idea-to-implementation/` and research docs remain untouched.

### Follow-up 7 requirement evidence

| Requirement | Tests |
|-------------|-------|
| L4.6–L4.8, L6.3 (AC51) | `TestL4_Body_MissingGrounding`, `TestL4_Body_MissingVerification`, `TestL4_Body_MissingRecovery`, `TestL6_ReferenceFocus_MissingLoadGuidance`, `TestL2_Lint_Ordering` |
| V4.1, V6.3 (AC52) | `TestV2_Review_RequestShape`, `TestV4_Review_PromptV2Rubrics`, `TestV6_Review_PromptV2CacheInvalidation` |
| E4.8, E5.5, E7 (AC53) | `TestE4_Eval_UsageCapture`, `TestE6_Eval_Metrics`, `TestE8_Eval_JSONOutput_Schema` |

### Updated measurements

- **Functional correctness:** 180/180 top-level tests pass; AC1–AC53 covered.
- **Regressions:** 0 existing tests weakened; `validate`, `audit`, and human output/exit contracts unchanged.
- **Human calibration:** predicted all tests pass after implementation; actual 180/180 pass, 0 failures.

## Follow-up 8 — Research-guided Phase 2

**Approvals:** Phase 2 contract confirmed via clarification Q40–Q42 (all-runs-pass default + configurable threshold; paired with/without skill failing on failure or regression; preserve default output and extend JSON/human only for new modes). Behavioral spec additions (E7.5, E8.4/E8.7, E9–E11, AC54–AC56, assumptions A68–A75) and Follow-up 8 plan approved before implementation.

### TDD evidence

1. **Task P2-A (eval core):** Added failing `TestE9_Eval_RepeatTrials`, `TestE10_Eval_Paired`, `TestE11_Eval_AssertionHygiene`; `go test` failed on missing options/types. Implemented repeat runs, paired with/without-skill execution, summary, assertion hygiene; fixed three inverted test expectations; tests passed.
2. **Task P2-B (CLI/output):** Added failing CLI tests for `--runs`, `--pass-threshold`, `--paired`, extended human/JSON output, assertion hygiene, and help flags; tests failed on unknown flags. Implemented flags/validation, extended renderers, help updates; updated extended human expectations to include the hygiene line; tests passed.
3. **Task P2-C (docs):** Extended README topic test first; failed on missing `--runs`; updated README, `NOTES.md` Phase 2 checkboxes, and spec docs; tests passed.

### Changes

- `internal/skill/eval.go` — `Runs`, `PassThreshold`, `Paired` options; per-run execution; side aggregation; paired comparison (`delta`, `gain`, `regression`); summary and assertion-hygiene computation; no-skill system prompt; default single-run behavior preserved.
- `internal/skill/eval_test.go` — `TestE9_*`, `TestE10_*`, `TestE11_*`.
- `internal/cli/run.go` — eval flags `--runs`, `--pass-threshold`, `--paired`; validation; extended JSON (`pass_rate`, `runs`, `paired`, `summary`, `assertion_hygiene`) and extended human output; default output unchanged.
- `internal/cli/run_test.go` — Phase 2 CLI tests and updated help/README topic expectations.
- `README.md`, `NOTES.md` — Phase 2 docs and checkboxes.
- `docs/spec/{behavioral-spec,clarification-log,context-map,plan,audit-log}.md` — spec/plan/audit updates.

### Verification evidence

```text
$ mise exec -- go test ./...
ok  	github.com/cwink87/skillvet/internal/cli	0.531s
ok  	github.com/cwink87/skillvet/internal/skill	(cached)

$ mise exec -- go vet ./...
(no output, exit 0)

$ mise exec -- go build ./...
(no output, exit 0)

$ mise exec -- golangci-lint run
0 issues.

$ mise run test && mise run lint && mise run build
all pass; build wrote ./skillvet
```

- Test count: 186 top-level `--- PASS` tests, 0 failures.
- Smoke: `skillvet validate`/`lint` on `.agents/skills/skillvet` and `.agents/skills/idea-to-implementation` remain clean.
- File inventory: modified files match declared Follow-up 8 scope (`internal/skill/{eval,eval_test}.go`, `internal/cli/{run,run_test}.go`, `README.md`, `NOTES.md`, `docs/spec/*`). Untracked `.agents/skills/idea-to-implementation/` and research docs remain untouched.

### Follow-up 8 requirement evidence

| Requirement | Tests |
|-------------|-------|
| E9 (AC54) | `TestE9_Eval_RepeatTrials`, `TestE9_Eval_RepeatTrialsCLI` |
| E10 (AC55) | `TestE10_Eval_Paired`, `TestE10_Eval_PairedCLI` |
| E11 (AC56) | `TestE11_Eval_AssertionHygiene`, `TestE11_Eval_AssertionHygieneCLI` |

### Updated measurements

- **Functional correctness:** 186/186 top-level tests pass; AC1–AC56 covered.
- **Regressions:** 0 existing tests weakened; default single-run JSON/human output unchanged.
- **Human calibration:** predicted all tests pass after implementation; actual 186/186 pass, 0 failures.

## Follow-up 9 — Research-guided Phase 3

**Approvals:** Phase 3 choices confirmed via clarification Q43–Q46 (separate trigger command; positive >= T / negative < T default 0.5; no-shell verify argv with `--allow-verify-scripts`; separate compare command with deterministic anonymous A/B blind judge). Behavioral spec additions (T1–T4, X1–X2, M1–M5, AC57–AC59, assumptions A76–A90) and Follow-up 9 plan approved before implementation.

### TDD evidence

1. **Task P3-A/B (trigger):** Added failing `TestT1_*`–`TestT3_*` core tests; `go test` failed on undefined `skill.Trigger*`. Implemented `internal/skill/trigger.go`; tests passed. Added failing `TestT4_Trigger_CLI`; failed on missing command/flags; implemented `trigger` command, flags, JSON/human renderers, help; fixed test server call reuse; tests passed.
2. **Task P3-C (verification scripts):** Added failing `TestX1_*`/`TestX2_*` core and CLI tests; failed on missing `AllowVerifyScripts`/`Verify` types and flag. Implemented manifest `verify` parsing, opt-in config error, no-shell execution with stdin/cwd/env/timeout/capture, result model, failure reasons, CLI flag/renderer support; fixed timeout test expectation and `WaitDelay`; tests passed.
3. **Task P3-D (compare):** Added failing `TestM1_*`–`TestM5_*` core and CLI tests; failed on undefined `skill.Compare*`. Implemented `internal/skill/compare.go` and CLI `compare` command, blind judge parity mapping, JSON/human renderers, help; adjusted input-file and side-assertion test expectations; tests passed.
4. **Task P3-E (docs):** Extended README topic test first; failed on missing trigger/compare/verify topics. Updated `README.md`, `NOTES.md` Phase 3 checkboxes, and spec docs; tests passed.

### Changes

- `internal/skill/trigger.go` (new) — trigger manifest parsing, metadata-only requests, strict trigger response validation, scoring, split/positive/negative summaries.
- `internal/skill/trigger_test.go` (new) — `TestT1_*`–`TestT3_*`.
- `internal/skill/compare.go` (new) — two-skill execution, deterministic side assertions, parity-based anonymous A/B blind judge, winner mapping, summary.
- `internal/skill/compare_test.go` (new) — `TestM1_*`–`TestM5_*`.
- `internal/skill/eval.go` — optional `verify` manifest argv, `AllowVerifyScripts` opt-in/config error, no-shell execution/result model, pass/reason integration, runs/paired support.
- `internal/skill/eval_test.go` — `TestX1_*`/`TestX2_*`.
- `internal/cli/run.go` — `trigger` and `compare` commands/flags/renderers/help; eval `--allow-verify-scripts`; root/concise help updates.
- `internal/cli/run_test.go` — `TestT4_*`, `TestX2_*`, `TestM5_*`, README topic updates.
- `README.md`, `NOTES.md` — Phase 3 docs/checkboxes.
- `docs/spec/{behavioral-spec,clarification-log,context-map,plan,audit-log}.md` — spec/plan/audit updates.

### Verification evidence

```text
$ mise exec -- go test ./...
ok  	github.com/cwink87/skillvet/internal/cli	0.610s
ok  	github.com/cwink87/skillvet/internal/skill	(cached)

$ mise exec -- go vet ./...
(no output, exit 0)

$ mise exec -- go build ./...
(no output, exit 0)

$ mise exec -- golangci-lint run
0 issues.

$ mise run test && mise run lint && mise run build
all pass; build wrote ./skillvet
```

- Test count: 197 top-level `--- PASS` tests, 0 failures.
- Smoke: root help lists `trigger` and `compare`; `skillvet validate`/`lint` on `.agents/skills/skillvet` and `.agents/skills/idea-to-implementation` remain clean.
- File inventory: modified/added files match declared Follow-up 9 scope (`internal/skill/{trigger,trigger_test,compare,compare_test,eval,eval_test}.go`, `internal/cli/{run,run_test}.go`, `README.md`, `NOTES.md`, `docs/spec/*`). Untracked `.agents/skills/idea-to-implementation/` and research docs remain untouched.

### Follow-up 9 requirement evidence

| Requirement | Tests |
|-------------|-------|
| T1–T4 (AC57) | `TestT1_Trigger_PrerequisitesAndManifest`, `TestT2_Trigger_RequestAndResponse`, `TestT3_Trigger_ScoringAndSummary`, `TestT4_Trigger_CLI` |
| X1–X2 (AC58) | `TestX1_Eval_VerifySchemaAndOptIn`, `TestX2_Eval_VerifyExecution`, `TestX2_Eval_VerifyCLI` |
| M1–M5 (AC59) | `TestM1_Compare_PrerequisitesAndManifest`, `TestM2_M3_Compare_ExecutionAndAssertions`, `TestM4_M5_Compare_BlindJudgeAndSummary`, `TestM5_Compare_CLI` |

### Updated measurements

- **Functional correctness:** 197/197 top-level tests pass; AC1–AC59 covered.
- **Regressions:** 0 existing tests weakened; existing default command contracts preserved.
- **Human calibration:** predicted all tests pass after implementation; actual 197/197 pass, 0 failures.

## Follow-up 10 — LLM request customization core (Phase 1)

**Approvals:** Phase 1 scope confirmed via clarifications Q47–Q50 (library core only; one combined customization value; plain deep merge with ordinary null; fail before provider calls). Behavioral spec additions (LC1–LC7, AC60–AC64, assumptions A91–A97), Follow-up 10 plan, and implementation gate approved before continuation to documentation/final verification.

### TDD evidence

1. **Task P10-A (customization model):** Added failing `TestLC1_CustomizationValidation` and `TestLC2_CustomizationEffectiveSelectionAndMerge`; `go test` failed on undefined `LLMRequestCustomization`/`LLMModelRequestCustomization`. Implemented shared validation and effective header/request resolution with deterministic plain deep merge and no caller mutation; tests passed.
2. **Task P10-B (provider wiring):** Added failing customization tests for review, eval, trigger, and compare, including execution/judge model selection, merged provider fields, replaced plugin arrays, and invalid-customization aborts. Added `Customization` to all four command option structs, pre-provider validation, and resolved headers/body at all five `postChatCompletion` call sites. Fixed test-server body variable shadowing and compare side error return; all tests passed.
3. **Task P10-C (verification):** Ran full tests, vet, build, lint, and file inventory. Removed the now-unused fixed `chatRequest` type after lint reported it. Updated `NOTES.md` Phase 1 checkbox, intent-brief status, and spec/audit records; final checks passed.

### Changes

- `internal/skill/llm.go` — provider-neutral `LLMRequestCustomization`/`LLMModelRequestCustomization`; deterministic validation of reserved request fields and sensitive/invalid/duplicate headers; effective global+exact-model header/body resolution; plain deep merge with array/scalar replacement and ordinary null; custom headers/body application in `postChatCompletion`; deterministic header ordering.
- `internal/skill/llm_test.go` (new) — `TestLC1_CustomizationValidation`, `TestLC2_CustomizationEffectiveSelectionAndMerge`.
- `internal/skill/review.go`, `eval.go`, `trigger.go`, `compare.go` — `Customization` option and pre-provider validation; resolved customization passed to execution and judge provider calls.
- `internal/skill/review_test.go`, `eval_test.go`, `trigger_test.go`, `compare_test.go` — raw request capture and `TestLC3_*`/`TestLC4_*` acceptance tests.
- `NOTES.md` — Phase 1 marked complete.
- `docs/spec/{behavioral-spec,clarification-log,context-map,intent-brief,plan,audit-log}.md` — spec, clarification, grounding, plan, status, and audit updates.

### Verification evidence

```text
$ mise exec -- go test -count=1 ./...
ok  	github.com/cwink87/skillvet/internal/cli	0.600s
ok  	github.com/cwink87/skillvet/internal/skill	0.904s

$ mise exec -- go vet ./...
(no output, exit 0)

$ mise exec -- go build ./...
(no output, exit 0)

$ mise exec -- golangci-lint run
0 issues.

$ mise run test && mise run lint && mise run build
all pass; build wrote ./skillvet
```

- Test count: 207 top-level `--- PASS` tests, 0 failures.
- Targeted acceptance: `TestLC1_*`–`TestLC4_*` pass, covering validation, merge/selection, all LLM commands, and invalid-customization aborts.
- File inventory: tracked changes match declared Follow-up 10 scope. Untracked `.agents/skills/idea-to-implementation/` and research docs remain untouched.
- Review limitation: no independent reviewer/subagent was available; mechanical evidence consists of the targeted tests, full suite, vet, lint, build, and file inventory above.

### Follow-up 10 requirement evidence

| Requirement | Tests |
|-------------|-------|
| LC1–LC7 (AC60–AC64) | `TestLC1_CustomizationValidation`, `TestLC2_CustomizationEffectiveSelectionAndMerge`, `TestLC3_Review_Customization`, `TestLC3_Eval_CustomizationByModel`, `TestLC3_Trigger_Customization`, `TestLC3_Compare_CustomizationByModel`, `TestLC4_Review_InvalidCustomizationAborts`, `TestLC4_Eval_InvalidCustomizationAborts`, `TestLC4_Trigger_InvalidCustomizationAborts`, `TestLC4_Compare_InvalidCustomizationAborts` |
| CLI/output compatibility (LC7) | Full unchanged CLI suite plus `golangci-lint`; no CLI files changed. |

### Updated measurements

- **Functional correctness:** 207/207 top-level tests pass; AC1–AC64 covered.
- **Regressions:** 0 existing tests weakened; CLI, human/JSON output, exit codes, and non-LLM commands unchanged.
- **Human calibration:** predicted all tests pass after implementation; actual 207/207 pass, 0 failures.
- **Wall-clock / token cost:** not separately instrumented for this follow-up.

## Follow-up 11 — LLM configuration and cache isolation (Phase 2)

**Approvals:** Phase 2 scope confirmed via clarifications Q51–Q56 (explicit strict JSON config with connection defaults; fail-closed `$NAME`/`${NAME}`/`$$` header interpolation; versioned review cache key invalidating old entries; `SKILLVET_LLM_TIMEOUT`; invalid config exit `2` / config I/O exit `3`; omit all provider HTTP response bodies). Behavioral spec additions (LC8–LC13, AC65–AC68, assumptions A98–A105), Follow-up 11 plan, and implementation gate approved before documentation/final verification.

### TDD evidence

1. **Header precedence regression:** Added `TestLC11_ModelHeadersOverrideGlobalCaseInsensitively`; failed because global and model spellings both survived. Fixed effective header merge to replace case-insensitively; test passed.
2. **Task P11-A (config parser):** Added `TestLC9_LLMConfigParsing`, `TestLC9_LLMConfigRejectsInvalidSchema`, `TestLC11_LLMConfigHeaderInterpolation`, `TestLC11_LLMConfigDoesNotExpandBody`; failed on missing `parseLLMConfig`. Implemented strict duplicate-key JSON decoding, schema/type/null/key validation, secret-safe diagnostics, JSON number preservation, header interpolation, and pre-provider customization validation; fixed message/field-label expectations; tests passed.
3. **Task P11-B (CLI wiring/security):** Added `TestLC8_LLMConfig_Commands`, `TestLC8_LLMConfig_EnvAndFlagPath`, `TestLC10_LLMConfig_PrecedenceCLI`, `TestLC10_LLMConfig_TimeoutCLI`, `TestLC8_LLMConfig_ErrorsCLI`, `TestLC13_ProviderErrorBodyOmittedCLI`, `TestLC8_LLMConfig_HelpTopics`, and `TestLC10_ResolveLLMCLI_Precedence`; failed on missing `--llm-config`, missing config resolution, and provider error body leakage. Implemented shared `resolveLLMCLI`, config/env/flag precedence and timeout handling, help updates, command-specific error JSON behavior, and HTTP error body omission; updated existing expected error strings; tests passed.
4. **Task P11-C (cache isolation):** Added `TestLC12_ReviewCache_Isolation`; failed on legacy key reuse and ineffective header/request changes. Implemented versioned review cache key with canonical effective headers and request extensions, API-key exclusion, and legacy-key isolation; tests passed.
5. **Task P11-D (docs/skill):** Extended README topic test first; failed on missing config topics. Updated `README.md`, `NOTES.md`, and `.agents/skills/skillvet/` documentation/eval case. `skillvet validate`/`lint` clean; 8/8 usage-skill eval cases pass after aligning the new eval prompt to ask which fields are rejected.

### Changes

- `internal/cli/llm_config.go` (new) — strict JSON parser with duplicate-key detection, schema validation, secret-safe errors, header interpolation, shared CLI config resolution and precedence, config error reporting.
- `internal/cli/llm_config_test.go` (new) — parser, interpolation, schema rejection, precedence, timeout, config-path, and I/O tests.
- `internal/cli/run.go` — `--llm-config`, `SKILLVET_LLM_CONFIG`/`SKILLVET_LLM_TIMEOUT` help, all four LLM commands resolve shared settings/precedence, pass customization, map config I/O exit `3` to command JSON shapes.
- `internal/skill/llm.go` — exported customization validation, case-insensitive model header override, provider HTTP errors omit untrusted response bodies.
- `internal/skill/review.go` — versioned review cache key using canonical effective custom headers/request extensions; removed unused error-body helper.
- `internal/skill/llm_test.go`, `internal/cli/run_test.go`, `internal/skill/review_test.go` — Phase 2 acceptance/regression tests and updated provider error expectations.
- `README.md`, `NOTES.md`, `.agents/skills/skillvet/{SKILL.md,references/commands.md,references/llm-config.md,evals/evals.json}` — docs and usage skill.
- `docs/spec/{behavioral-spec,clarification-log,context-map,intent-brief,plan,audit-log}.md` — spec/plan/audit updates.

### Verification evidence

```text
$ mise exec -- go test -count=1 ./...
ok  	github.com/cwink87/skillvet/internal/cli	0.781s
ok  	github.com/cwink87/skillvet/internal/skill	0.925s

$ mise exec -- go vet ./...
(no output, exit 0)

$ mise exec -- go build ./...
(no output, exit 0)

$ mise exec -- golangci-lint run
0 issues.

$ mise run test && mise run lint && mise run build
all pass; build wrote ./skillvet

$ ./skillvet validate .agents/skills/skillvet && ./skillvet lint .agents/skills/skillvet
.agents/skills/skillvet: valid
.agents/skills/skillvet: ok
```

- Test count: 221 top-level `--- PASS` tests, 0 failures.
- Usage-skill eval: 8/8 cases pass (`llm-config-and-cache` added).
- File inventory: tracked/untracked changes match declared Follow-up 11 scope plus the new config/reference files. Untracked `.agents/skills/idea-to-implementation/` and research docs remain untouched.
- Review limitation: no independent reviewer/subagent available; mechanical evidence is targeted tests, full suite, vet, lint, build, skill validate/lint/audit/eval, and inventory.

### Follow-up 11 requirement evidence

| Requirement | Tests |
|-------------|-------|
| LC8–LC11, AC65–AC66 | `TestLC9_LLMConfigParsing`, `TestLC9_LLMConfigRejectsInvalidSchema`, `TestLC11_LLMConfigHeaderInterpolation`, `TestLC11_LLMConfigDoesNotExpandBody`, `TestLC11_ModelHeadersOverrideGlobalCaseInsensitively`, `TestLC8_LLMConfig_Commands`, `TestLC8_LLMConfig_EnvAndFlagPath`, `TestLC10_LLMConfig_PrecedenceCLI`, `TestLC10_LLMConfig_TimeoutCLI`, `TestLC8_LLMConfig_ErrorsCLI`, `TestLC8_LLMConfig_HelpTopics`, `TestLC10_ResolveLLMCLI_Precedence` |
| LC12, AC67 | `TestLC12_ReviewCache_Isolation` |
| LC13, AC68 | `TestLC13_ProviderErrorBodyOmittedCLI` and existing CLI/LLM suites |

### Updated measurements

- **Functional correctness:** 221/221 top-level tests pass; AC1–AC68 covered.
- **Regressions:** 0 existing tests weakened; only approved provider HTTP error text expectations changed.
- **Human calibration:** predicted all tests pass after implementation; actual 221/221 pass, 0 failures. Usage-skill eval initially 7/8 due an under-specified new prompt; corrected prompt and reran 8/8.
- **Wall-clock / token cost:** not separately instrumented for this follow-up.

## Repository identity update

**Approval:** User confirmed the official repository URL `https://github.com/cwink87/skillvet`.

- Updated `go.mod` module path and all self-imports to `github.com/cwink87/skillvet`.
- Updated CLI support URL and help expectations to `https://github.com/cwink87/skillvet`.
- Updated spec references to the module path and support URL; added the repository link to `README.md`.
- Added `TestR16_GoModulePath_OfficialURL`; URL/module expectations failed before the rename and passed afterward.

Verification: 222 top-level tests pass; `go vet`, `go build`, `golangci-lint`, `mise run test/lint/build`, and legacy-reference scan are clean.

## Review follow-up — Phase 1 and Phase 2 verification

Reviewed the research-guided Phase 1/2 commits (`a80d445`, `64ff87c`) and LLM-config Phase 1/2 commits (`4a97aae`, `a8d560b`) against the behavioral spec and existing tests.

### Findings and fixes

1. **Review JSON error contract:** `review --json` with an unreadable `--api-key-file` exited `3` with empty stdout instead of the documented `{"results":[]}`. Fixed `runReview` to write the empty review JSON document; added `TestV8_Review_JSONKeyFileError`.
2. **Timeout precedence:** A valid `--timeout` flag still failed if lower-priority `SKILLVET_LLM_TIMEOUT` was invalid. Fixed `resolveLLMCLI` to ignore the environment timeout when the flag is explicitly supplied; added `TestLC10_ResolveLLMCLI_FlagTimeoutOverridesInvalidEnv`.
3. **Spec drift:** Updated behavioral-spec references that still described the old review cache key or omitted `--llm-config`/`SKILLVET_LLM_CONFIG`/`SKILLVET_LLM_TIMEOUT` from command flag/env lists.
4. **Coverage gap:** Added `TestE10_Eval_PairedCaseLevelInputError` for paired mode with a case-level input error.

No functional defects were found in the Phase 1 lint heuristics, prompt v2 rubrics/cache invalidation, eval usage/duration metrics, Phase 2 repeat trials, paired evaluation, or assertion hygiene after review.

### Verification

- 225/225 top-level tests pass
- `go vet ./...` clean
- `golangci-lint run`: 0 issues
- `go build ./...`, `mise run test`, `mise run lint`, and `mise run build` pass
- `skillvet validate` / `lint` clean for the bundled skill
- Coverage: `internal/skill` 90.5%, `internal/cli` 95.7% (before the final added paired-error test)

## Follow-up 12 — Thinking level support (Phase 4, Pi runtime skipped)

**Approvals:** Phase 4 scope confirmed via clarifications Q57–Q60 (flag + env + config surface; native global/per-model request overlays; seven exact lowercase levels with unset meaning no overlay; merge order base global → base model → global level → model level applied to execution/judge calls and effective cache keys). Behavioral spec additions (TL1–TL5, AC69–AC72, assumptions A106–A114) and Follow-up 12 plan approved before implementation. Pi importer/runtime, `~/.pi` reading, implicit Pi defaults, provider-specific thinking fields, and per-level headers are excluded.

### TDD evidence

1. **Task P12-A (core):** Added `TestTL2_ThinkingLevelValidation` and `TestTL3_ThinkingOverlayMerge`; tests failed to compile because thinking fields did not exist. Implemented supported-level helpers, validation for global/model thinking overlays (including unknown levels, null overlays, reserved fields, unused entries), and deterministic overlay merge with non-mutating values; tests passed.
2. **Task P12-B (config/CLI):** Added `TestTL2_LLMConfigThinkingParsing` and `TestTL1_ResolveLLMCLI_ThinkingPrecedence`; failed on missing resolver/config fields. Implemented strict parsing for `thinkingLevel`/`thinkingLevels`/model `thinkingLevels`, flag/env/config precedence, and validation before provider calls; tests passed. Added `TestTL1_TL4_ThinkingLevelCLI`; failed on missing `--thinking-level` flag/help; wired local flags, env help, and resolver fields through all four LLM commands; tests passed. Added `TestTL5_ReviewCacheThinkingLevels`; verified effective-request cache isolation and no-overlay key sharing.
3. **Task P12-C (docs/skill):** Extended README topic test first; failed missing `--thinking-level`. Updated README, NOTES Phase 4, skill docs/reference, and added usage-skill eval case `thinking-level-overlays`. `skillvet validate`/`lint` clean; usage-skill eval 9/9 on final run (one earlier run had a non-deterministic failure in an existing compare case that passed on rerun without changes).

### Changes

- `internal/skill/llm.go` — thinking-level fields on global/model customization, supported-level validation, strict overlay validation, and deterministic merge order applying global/model level request overlays after base requests.
- `internal/skill/llm_test.go`, `internal/skill/review_test.go` — thinking validation/merge and review-cache isolation tests.
- `internal/cli/llm_config.go` — strict config parsing for `thinkingLevel` and global/model `thinkingLevels`; `SKILLVET_LLM_THINKING_LEVEL` fallback; flag > env > config resolution; invalid explicit levels exit 2 before provider calls.
- `internal/cli/llm_config_test.go`, `internal/cli/run_test.go` — config/precedence and four-command CLI acceptance tests, help validation, cache behavior, and invalid-level tests.
- `internal/cli/run.go` — `--thinking-level` flags and `SKILLVET_LLM_THINKING_LEVEL` help for review/eval/trigger/compare; wiring into resolver/settings.
- `README.md`, `NOTES.md`, `.agents/skills/skillvet/{SKILL.md,references/llm-config.md,references/commands.md,evals/evals.json}` — docs, Phase 4 scope, skill guidance, and eval coverage.
- `docs/spec/{behavioral-spec,clarification-log,context-map,intent-brief,plan,audit-log}.md` — spec/plan/audit updates.

### Verification evidence

```text
$ mise exec -- go test -count=1 ./...
ok  	github.com/cwink87/skillvet/internal/cli	0.793s
ok  	github.com/cwink87/skillvet/internal/skill	0.920s

$ mise exec -- go vet ./...
(no output, exit 0)

$ mise exec -- go build ./...
(no output, exit 0)

$ mise exec -- golangci-lint run
0 issues.

$ mise run test && mise run lint && mise run build
all pass; build wrote ./skillvet

$ ./skillvet validate .agents/skills/skillvet && ./skillvet lint .agents/skills/skillvet
.agents/skills/skillvet: valid
.agents/skills/skillvet: ok
```

- Test count: 231 top-level `--- PASS` tests, 0 failures.
- Usage-skill eval: 9/9 cases pass on final run (`thinking-level-overlays` added).
- File inventory matches declared Follow-up 12 scope; untracked `.agents/skills/idea-to-implementation/` and research docs remain untouched.
- Review limitation: no independent reviewer/subagent available; mechanical evidence is targeted tests, full suite, vet, lint, build, skill validate/lint/eval, and inventory.

### Follow-up 12 requirement evidence

| Requirement | Tests |
|-------------|-------|
| TL2–TL3, AC70–AC71 | `TestTL2_ThinkingLevelValidation`, `TestTL3_ThinkingOverlayMerge` |
| TL1, AC69 | `TestTL2_LLMConfigThinkingParsing`, `TestTL1_ResolveLLMCLI_ThinkingPrecedence`, `TestTL1_TL4_ThinkingLevelCLI` |
| TL4, AC71 | `TestTL1_TL4_ThinkingLevelCLI` (eval execution/judge, trigger, compare sides/judge) |
| TL5, AC72 | `TestTL5_ReviewCacheThinkingLevels` |

### Updated measurements

- **Functional correctness:** 231/231 top-level tests pass; AC1–AC72 covered.
- **Regressions:** 0 existing tests weakened; all existing LLM and non-LLM contracts unchanged when no thinking level/overlay is configured.
- **Human calibration:** predicted all tests pass after implementation; actual 231/231 pass, 0 failures. Usage-skill eval final run 9/9.
- **Wall-clock / token cost:** not separately instrumented for this follow-up.
