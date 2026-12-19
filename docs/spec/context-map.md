# Context Map

## Repository facts

- Repository is greenfield for Go: no `go.mod`, no `.go` files, no tests, no `mise.toml`.
- Existing content: `docs/agent-skill-authoring-research.md`, `docs/ai-coding-agent-workflow-research.md`, `.agents/skills/idea-to-implementation/`, `docs/spec/` (this spec set).
- Git status baseline before implementation: deleted `ai-coding-agent-workflow-research.md` (root), untracked `.agents/`, `docs/`. Implementation must not touch these unrelated paths.
- `mise` version: `2026.12.2 linux-x64`.
- Available mise tools (installed): `go 1.27.4`, `golangci-lint 2.15.0` and `2.16.0`; no repo-level `mise.toml` yet, so `mise` shims report "No version is set for shim: go" until config exists.
- Build/test commands after setup:
  - `mise exec -- go test ./...`
  - `mise exec -- go vet ./...`
  - `mise exec -- go build ./...`
  - `mise exec -- golangci-lint run`
  - mise tasks: `mise run test`, `mise run lint`, `mise run build`.

## External grounding

- Agent Skills spec: https://agentskills.io/specification (and `docs/specification.mdx` in upstream repo).
  - Required `SKILL.md`, YAML frontmatter + Markdown body.
  - Fields: `name`, `description`, `license`, `compatibility`, `metadata`, `allowed-tools`.
  - Constraints: name 1–64, lowercase alphanumeric + hyphens, no leading/trailing/consecutive hyphens, match parent dir; description 1–1024 non-empty; compatibility 1–500; metadata map string→string; allowed-tools space-separated string (experimental).
  - Recommendations: description what/when, progressive disclosure (<500 lines, <5000 tokens), one-level-deep file references, relative paths from skill root, optional dirs conventions.
- Reference validator `skills-ref` (upstream `skills-ref/src/skills_ref/{validator,parser,cli}.py`):
  - Rejects unknown fields (aligns with our R3).
  - Accepts Unicode names + NFKC normalization, accepts lowercase `skill.md`, coerces metadata values to strings — conflicts resolved by user decisions: ASCII-only, require `SKILL.md`, strict string metadata.
  - Accepts `SKILL.md` file path argument — out of scope (directories only).
- clig.dev guidelines applied: `--help`/`-h` everywhere, concise help on missing args, stdout/stderr separation, standard flags (`--json`, `-q/--quiet`, `--no-color`, `--version`), exit-code mapping, no catch-all/abbreviations, `--` terminator, color auto-detection with `NO_COLOR`/`TERM=dumb`/`--no-color`, support URL, no prompts.

## Files, functions, and tests the change will touch

| Path | Symbol / API | Role in change | Evidence |
|------|--------------|----------------|----------|
| `mise.toml` | `[tools]`, `[tasks]` | Pin Go 1.27.4 and golangci-lint 2.16.0; define test/lint/build tasks | `mise ls` shows installed versions; user constraint |
| `.golangci.yml` | linter config | Keep lint deterministic and enable vet/gofmt checks | R16 |
| `go.mod`, `go.sum` | module `github.com/cwink87/skillvet` | Go module and code dependencies; add `github.com/yuin/goldmark` (CommonMark AST) and `golang.org/x/net/html` (HTML link/image attributes) | R16.2 |
| `internal/skill/types.go` | `Finding`, `Result`, code constants | Public validation result model | R11, R14, R15 |
| `internal/skill/parse.go` | `parseSkillMD` | Frontmatter delimiter extraction, CRLF normalization, YAML mapping parse, body extraction | R2 |
| `internal/skill/validate.go` | `Validate(path string) Result` | Path checks, field rules, allowed-tools token shape, body line/token warnings | R1–R10 |
| `internal/skill/references.go` | `validateWarnings`, Markdown extraction, chain traversal | CommonMark AST reference extraction (links, reference links, autolinks, HTML, inline code, code blocks); nested chain/cycle traversal; referenced-file size warnings; dedupe | R10.3–R10.7 |
| `internal/skill/validate_test.go` | requirement tests `TestR1_*`…`TestR10_*` | Fail-to-pass acceptance tests for validator behavior (updated R9/R10 line rules) | AC1–AC11, AC18 |
| `internal/skill/references_test.go` | requirement tests `TestR10_Reference_*` | Markdown extraction, chain/cycle, and referenced-file size tests | AC11, AC21, AC22 |
| `internal/skill/lint.go` | `Lint(path string) LintResult`, `LintFinding` | Separate advisory heuristic layer: description, body structure (including grounding/verification/recovery), scripts, reference focus/load guidance; shared parser/Markdown extraction | L1–L6, AC51 |
| `internal/skill/lint_test.go` | requirement tests `TestL*_*` | Fail-to-pass acceptance tests for lint heuristics, prerequisites, and research-guided codes | AC23–AC28, AC51 |
| `internal/skill/audit.go` | `Audit(paths []string) AuditResult`, `AuditFinding`, `AuditInputError` | Separate corpus audit layer: path dedupe, duplicate name, metadata conflict, description duplicate/similarity, trigger phrase overlap | C1–C6 |
| `internal/skill/audit_test.go` | requirement tests `TestC*_*` | Fail-to-pass acceptance tests for corpus audit checks | AC30–AC34 |
| `internal/skill/review.go` | `Review(path string, opts ReviewOptions) ReviewResult`, `ReviewFinding` | Opt-in LLM review: bundle builder, prompt v2/rubrics, response validation, cache; uses shared provider helper | V1–V6, AC52 |
| `internal/skill/review_test.go` | requirement tests `TestV*_*` | Fail-to-pass acceptance tests for bundle/request/response/cache/provider and prompt v2 rubrics | AC36–AC40, AC52 |
| `internal/skill/llm.go` | shared chat-completions helper (`chatMessage`, `postChatCompletion`, endpoint normalization) | Shared OpenAI-compatible request/auth/timeout/error handling for review and eval; now returns parsed token usage | V2, E4, AC53 |
| `internal/skill/eval.go` | `Eval(path string, opts EvalOptions) EvalResult`, `EvalOptions` (`Runs`, `PassThreshold`, `Paired`, `AllowVerifyScripts`), `EvalCaseResult`, `EvalRunResult`, `EvalSideResult`, `EvalPairedResult`, `EvalSummary`, `EvalAssertionHygiene`, `EvalVerifyResult` | Eval core: manifest/inputs/prompts, execution, assertions, judge, repeat trials, paired with/without-skill runs, assertion hygiene, metrics, optional verification argv execution | E1–E11, X1–X2, AC42–AC47, AC53–AC56, AC58 |
| `internal/skill/eval_test.go` | requirement tests `TestE1_*`…`TestE11_*`, `TestX*_*` | Fail-to-pass acceptance tests for eval core, metrics, repeat/paired/hygiene, verification scripts | AC42–AC47, AC53–AC56, AC58 |
| `internal/skill/trigger.go` | `Trigger(path string, opts TriggerOptions) TriggerResult`, `TriggerCaseResult`, `TriggerRunResult`, `TriggerSummary` | Trigger evaluation: `evals/triggers.json` parsing, metadata-only provider requests, scoring, split/positive/negative summaries | T1–T4, AC57 |
| `internal/skill/trigger_test.go` | requirement tests `TestT*_*` | Fail-to-pass acceptance tests for trigger manifest/request/scoring/output model | AC57 |
| `internal/skill/compare.go` | `Compare(current, baseline string, opts CompareOptions) CompareResult`, `CompareCaseResult`, `CompareSideResult`, `CompareSummary` | Blind skill-version comparison: two-skill execution, assertions, anonymous A/B judge, winner mapping | M1–M5, AC59 |
| `internal/skill/compare_test.go` | requirement tests `TestM*_*` | Fail-to-pass acceptance tests for compare prerequisites/execution/blind judge/output | AC59 |
| `internal/cli/run.go` | `Run(args []string, opts Options) int` | Command dispatch, help/version, flags, human/JSON output, color/quiet, exit-code aggregation; eval verify opt-in; new `trigger` and `compare` commands with dedicated renderers | R11–R15, E7–E11, T4, M5, AC53–AC59 |
| `internal/cli/run_test.go` | requirement tests `TestR11_*`…`TestR15_*`, `TestL*_*`, `TestC*_*`, `TestV*_*`, `TestE*_*`, `TestT*_*`, `TestM*_*` | Fail-to-pass acceptance tests for CLI behavior, eval verify flag, trigger/compare commands and outputs | AC12–AC18, AC29, AC35, AC41, AC48–AC59 |
| `cmd/skillvet/main.go` | `main` | Wire `os.Args`, stdout/stderr, env, TTY detection into `cli.Run` | R13, R14 |
| `README.md` | docs | Usage, exit codes, output contracts, rule/warning codes, non-goals | R17 |

## Existing tests relevant to the change

- None (greenfield). New tests are requirement-driven and must fail before implementation.

## Conflicts between spec and repository/external sources

- Spec says `SKILL.md`; reference validator accepts `skill.md`. Resolved: require `SKILL.md` (Q7).
- Spec says "unicode lowercase alphanumeric (`a-z`, `0-9`)"; reference accepts Unicode + NFKC. Resolved: ASCII-only, no normalization (Q5, A1).
- Spec says metadata is string→string; reference coerces values to strings. Resolved: strict error on non-string values (A2).
- Spec says `1-500 characters` for compatibility; reference only enforces max. Resolved: enforce 1–500 (Q/A4).
- Spec's recommendations are partly subjective; resolved: only objective warnings (Q8, A6, A7).
- Reference CLI sends validation errors to stderr and supports file paths; resolved: reports to stdout and directories only (Q9, Q11).
- Research doc recommends `evals/evals.json` with prompts/expected outputs/assertions and mentions paired/repeated trials; resolved for eval v1: default `evals/evals.json` with `--evals` override, deterministic assertions + optional LLM judge, single run pass/fail, no cache; paired/repeat trials deferred (Q29–Q36, A45–A60).

## Follow-up 10 context map

| Path | Symbol / API | Role in change | Evidence |
|------|--------------|----------------|----------|
| `internal/skill/llm.go` | `chatOptions`, `LLMRequestCustomization`, `postChatCompletion` | Shared customization type, validation, effective header/body resolution, and request assembly for all LLM calls | All five provider calls construct `chatOptions`; the request body is assembled from required fields plus resolved extensions |
| `internal/skill/review.go` | `ReviewOptions`, `callReviewProvider` | Exposes customization for review requests; cache behavior unchanged | `Review` passes BaseURL/APIKey/Timeout to `postChatCompletion` |
| `internal/skill/eval.go` | `EvalOptions`, `executeEvalRun`, `callEvalJudge` | Exposes customization for execution and judge calls selected by their respective model names | Both calls construct `chatOptions` with different model arguments |
| `internal/skill/trigger.go` | `TriggerOptions`, `executeTriggerRun` | Exposes customization for trigger requests | Each run constructs `chatOptions` |
| `internal/skill/compare.go` | `CompareOptions`, `executeCompareSide`, `callCompareJudge` | Exposes customization for current/baseline execution and blind judge calls | Side and judge calls use their respective model arguments |
| `internal/skill/review_test.go`, `eval_test.go`, `trigger_test.go`, `compare_test.go` | provider servers and command tests | Fail-to-pass request/header/customization tests; default behavior regressions | Existing servers capture typed requests/headers but not raw extension fields |
| `internal/cli/run.go`, `internal/cli/run_test.go` | CLI dispatch and output | No Phase 1 changes; existing CLI tests prove contracts remain unchanged | No CLI flag/config surface is in scope |

## Follow-up 11 context map

- `internal/cli/run.go`: the four `new*Cmd` / `run*` pairs currently resolve flags and env separately, use a 60s Cobra default, and construct skill option structs. Add shared config resolution without altering non-LLM command paths.
- `internal/skill/llm.go`: `LLMRequestCustomization`, `validateLLMRequestCustomization`, and `resolveLLMRequestCustomization` validate/merge fields; current case-different global/model header spellings both survive, violating intended model precedence. `postChatCompletion` includes untrusted HTTP error body text.
- `internal/skill/review.go`: `reviewCacheKey` currently hashes prompt version, model, base URL, and bundle only; `Review` checks cache before calling the provider. Add versioned effective-customization isolation.
- `internal/cli/run_test.go`, `internal/skill/llm_test.go`, `internal/skill/review_test.go`: existing fake providers and cache tests support fail-to-pass acceptance checks. CLI HTTP-error text assertions must change for LC13.
- `README.md`, `.agents/skills/skillvet/`, `NOTES.md`, and `docs/spec/`: document the user-facing contract and track approvals and verification. Existing untracked idea skill and research documents are outside scope.

## Follow-up 12 context map

- `internal/skill/llm.go`: `LLMRequestCustomization`/`LLMModelRequestCustomization` already carry global/model headers and request extensions and resolve effective headers/request with reserved-field/header validation. Add thinking-level selection and per-level request overlay maps here; `resolveLLMRequestCustomization` is shared by review/eval/trigger/compare.
- `internal/cli/llm_config.go`: strict duplicate-key JSON parser and `resolveLLMCLI` currently handle connection fields, headers/request/models, interpolation, timeout and config env/flag precedence. Add `thinkingLevel`/`thinkingLevels` parsing and flag/env/config resolution.
- `internal/cli/run.go`: four LLM commands own `--llm-config`, config/flag resolution, help text and option passing. Add local `--thinking-level` flags and `SKILLVET_LLM_THINKING_LEVEL` help; pass selected customization unchanged through skill options.
- `internal/skill/review.go`: cache key already hashes canonical effective request from `resolveLLMRequestCustomization`; no separate key-version change is expected if effective request changes.
- `README.md`, `NOTES.md`, `.agents/skills/skillvet/`, `docs/spec/`: document the new surface and mark Phase 4 scope; existing untracked idea skill and research docs remain outside scope.
