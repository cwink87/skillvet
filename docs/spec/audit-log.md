# Audit Log — skillcheck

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
4. **Task 2.1 (R11–R15):** `internal/cli/run_test.go` written first. `mise exec -- go test ./internal/cli` failed with `no non-test Go files` before implementation. Implemented `internal/cli/run.go` and `cmd/skillcheck/main.go`; tests passed after fixing one test bug (below).
5. **Task 2.2 (R16–R17):** README test appended and failed (`no such file or directory: ../../README.md`). Wrote `README.md`; test passed.

## Test review (vacuity/hacking)

- Found one buggy assertion: `TestR15_MalformedInput_NoPanicOrStackTrace` searched for the substring `"panic"`, which matched the temporary directory path containing the test name (`...NoPanicOrStackTrace`). Fixed the test to check actual panic/stack-trace markers (`"panic:"`, `"goroutine "`, `"runtime error"`). Intent unchanged and strengthened.
- Tests are black-box at the `skill.Validate` and `cli.Run` boundaries; no internal implementation assertions.
- All tests assert requirement/acceptance behavior (codes, exit codes, output contracts, boundaries), not code shape.

## Changes

### Block 1 (validator core)
- `mise.toml` — pinned Go 1.27.4, golangci-lint 2.16.0; tasks `test`, `lint`, `build`.
- `.golangci.yml` — standard linters + gofmt formatter.
- `go.mod`, `go.sum` — module `github.com/cwink/skillcheck`; deps `gopkg.in/yaml.v3`, `github.com/spf13/cobra`.
- `internal/skill/types.go` — `Finding`, `Result`, add/finalize helpers.
- `internal/skill/parse.go` — CRLF normalization, exact `---` delimiters, YAML mapping parse, recursive duplicate-key detection, body extraction.
- `internal/skill/validate.go` — path/`SKILL.md` checks, field rules (name, description, license, compatibility, metadata, allowed-tools), unknown-field checks.
- `internal/skill/references.go` — line/token warnings, Markdown link/image + inline-code reference scan, hygiene warnings, dedupe.
- `internal/skill/validate_test.go` — R1–R10 requirement tests.

### Block 2 (CLI + docs)
- `internal/cli/run.go` — Cobra CLI (`validate`, `help`, root `--version`, persistent `--json`/`-q/--quiet`/`--no-color`), custom no-args concise help, exit codes 0/1/2/3, human/JSON renderers, color detection.
- `cmd/skillcheck/main.go` — process wiring and TTY detection.
- `internal/cli/run_test.go` — R11–R17 requirement tests.
- `README.md` — usage, flags, exit codes, output contracts, all rule/warning codes, non-goals, mise commands.
- `docs/spec/audit-log.md` — this file.

## Final verification evidence

Commands run from repo root:

```text
$ mise exec -- go test ./...
?   	github.com/cwink/skillcheck/cmd/skillcheck	[no test files]
ok  	github.com/cwink/skillcheck/internal/cli	0.020s
ok  	github.com/cwink/skillcheck/internal/skill	0.030s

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
- Manual smoke: built binary validated a temp skill (`exit=0`, human and JSON outputs), `--version` printed `skillcheck 0.1.0`, `--help` printed root help.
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

- **Functional correctness:** 75/75 top-level tests pass; all acceptance criteria AC1–AC20 satisfied by tests/checks.
- **Regressions:** 0 (greenfield; no existing tests).
- **Hidden-test risk:** mitigated by boundary tests (64/65, 1024/1025, 500/501, 499/500 lines, 19,999/20,000 runes) and explicit assumptions in spec.
- **Human review:** 5 user decisions/approvals (clarification rounds 1–3, spec+plan gate, Block 1 gate). Exact human review time not instrumented.
- **Wall-clock time:** not instrumented in this environment.
- **Token use / estimated cost:** not instrumented in this environment.
- **Human calibration:** predicted all tests pass after implementation; actual 75/75 pass, 0 failures.

## Follow-up fix (build task output)

- **Issue:** `mise run build` ran `go build ./...`, which compiles packages without writing a binary.
- **Change:** `mise.toml` build task now runs `go build -o skillcheck ./cmd/skillcheck`; `.gitignore` ignores `/skillcheck`; README documents that `mise run build` writes `./skillcheck`; R16.1/R16.3 updated; `TestR16_MiseConfig_PinsToolsAndTasks` asserts the build command (failed before the change).
- **Verification:** `mise run build` produced `./skillcheck`; `./skillcheck --version` printed `skillcheck 0.1.0`; full test/vet/lint suite green.

## Spec–code drift check

- All R1–R17 requirements are implemented and traced to tests/commands above.
- Known documented limitations match assumptions/non-goals: subjective recommendations not checked; bare prose paths not interpreted; no BOM stripping/NFKC/coercion; no recursive discovery/stdin/file-path args.
