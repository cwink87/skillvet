# Clarification Log

| ID | Type | Question | Answer | Resolution |
|----|------|----------|--------|------------|
| Q1 | Incompleteness | Does the draft intent brief match intent? | Confirmed as written. | Answered |
| Q2 | Ambiguity | Tool/binary name? | `skillvet`. | Answered |
| Q3 | Ambiguity | How to treat spec recommendations? | Hard requirements = errors; recommendations = warnings. | Answered |
| Q4 | Ambiguity | CLI command shape? | `skillvet validate <path>...` plus `version`/`help`; global flags `--json`, `--no-color`, `-q`, `--version`, `-h/--help`. | Answered |
| Q5 | Ambiguity | `name` character set (spec says "unicode lowercase alphanumeric (`a-z`, `0-9`)" while reference validator accepts Unicode)? | ASCII only: `a-z`, `0-9`, hyphen. | Answered |
| Q6 | Incompleteness | Unknown frontmatter fields? | Error on unknown fields. | Answered |
| Q7 | Ambiguity | Lowercase `skill.md` fallback? | Require `SKILL.md` (spec-literal). | Answered |
| Q8 | Incompleteness | Which recommendations become warnings? | Body line count (`>=500`), estimated body tokens (`>=5000`), file reference hygiene. Subjective guidance is a non-goal. | Answered |
| Q9 | Incompleteness | Positional input semantics? | Skill directories only, one or more; no recursion; no direct `SKILL.md` file paths. | Answered |
| Q10 | Ambiguity | Exit codes? | `0` valid, `1` validation failure, `2` usage error, `3` I/O failure. | Answered |
| Q11 | Ambiguity | Output contract and JSON shape? | Confirmed proposed contract: reports to stdout, usage errors to stderr, human lines `<path>: valid\|invalid`, JSON object `{valid, results:[{path, valid, errors, warnings}]}`, `-q` suppresses human stdout, color rules. | Answered |
| Q12 | Ambiguity | Go module path? | `github.com/cwink87/skillvet`. | Answered |
| Q13 | Ambiguity | What makes `allowed-tools` a valid space-separated string? | At least one non-whitespace token; any whitespace separates tokens; leading/trailing/multiple whitespace allowed; empty/whitespace-only is an error (`allowed-tools-format`). | Answered |
| Q14 | Ambiguity | How to extract references from code blocks? | Only fenced/indented code-block lines whose trimmed content is exactly one path-like token; ignore shell commands and Markdown link syntax inside code blocks. | Answered |
| Q15 | Ambiguity | Nested reference chain and cycle semantics? | Traverse existing local Markdown files only; direct references are allowed; any reference from a referenced file warns `reference-chain-too-deep`; ancestor targets warn `reference-cycle` and stop; non-Markdown targets are not traversed. | Answered |
| Q16 | Ambiguity | Referenced-file size thresholds? | Same as `SKILL.md`: ≥500 lines or ≥5000 estimated tokens (`reference-file-too-many-lines`, `reference-file-too-many-tokens`). | Answered |
| Q17 | Ambiguity | How does `lint` relate to existing `validate` warnings? | Keep `validate` unchanged; `lint` adds heuristic checks only. | Answered |
| Q18 | Incompleteness | Which heuristic rule groups? | Description quality, body structure, script hygiene, reference focus; license linting/validation left out. | Answered |
| Q19 | Ambiguity | Lint exit codes? | Advisory by default (0 even with findings); `--strict` exits 1 on findings; usage 2; prerequisite/I/O 3. | Answered |
| Q20 | Ambiguity | Lint output schema? | Dedicated lint schema: JSON `{results:[{path, findings:[{code,message,confidence,evidence}]}]}`; human `<path>: ok|N finding(s)` plus `warning [code] (confidence): message (evidence)`. | Answered |
| Q21 | Ambiguity | Audit discovery semantics? | Skill directories only (one or more); no recursive discovery; dedupe by cleaned absolute path. | Answered |
| Q22 | Incompleteness | Which corpus checks? | Duplicate skill name, metadata key value conflict, description similarity/duplicate, duplicate trigger phrase. | Answered |
| Q23 | Ambiguity | Audit exit/strictness contract? | Advisory by default (0 even with findings); `--strict` exits 1 on findings; usage 2; prerequisite/I/O 3. | Answered |
| Q24 | Ambiguity | Audit output schema? | Dedicated schema `{findings:[{code,message,confidence,evidence,skills:[...]}]}`; human `audit: ok|N finding(s)` plus `warning [code] (confidence): message (evidence; skills: ...)`. | Answered |
| Q25 | Ambiguity | Review provider/transport? | OpenAI-compatible HTTP endpoint (`--base-url`, `--model`, `--api-key-file`; env fallbacks); no network unless configured. | Answered |
| Q26 | Ambiguity | Review content scope? | SKILL.md + referenced Markdown + scripts text, capped at 64 KiB/file and 256 KiB total; manifest with sizes; skip binaries. | Answered |
| Q27 | Ambiguity | Review output/exit contract? | JSON `{results:[{path,findings:[{rubric_id,severity,confidence,evidence,suggestion}]}]}`; human `review: ok|N finding(s)` + `<severity> [rubric_id] (confidence): suggestion (evidence)`; exit 0 advisory, 1 strict findings, 2 usage, 3 input/provider. | Answered |
| Q28 | Ambiguity | Review caching? | File cache enabled by default under XDG cache, keyed by content hash + prompt version + model + base URL; `--no-cache` disables. | Answered |

| Q29 | Ambiguity | What does `eval` measure? | Skill execution via an OpenAI-compatible chat completion (single-turn, no tools). | Answered |
| Q30 | Ambiguity | How are eval cases defined? | Default `evals/evals.json` inside the skill directory; `--evals <file>` override; JSON only. | Answered |
| Q31 | Incompleteness | How are eval outputs graded? | Deterministic assertions plus an LLM judge when `expected_output` is present. | Answered |
| Q32 | Ambiguity | Eval run/exit contract? | Single run per case; pass/fail: exit 0 all pass, 1 any case fail, 2 usage/config, 3 input/provider; no advisory/strict mode. | Answered |
| Q33 | Ambiguity | Eval manifest schema? | `{"cases":[{"id","prompt","expected_output"?,"assertions"?,"input_files"?}]}` with assertion types `contains|not_contains|regex|exact`; input files relative to the manifest directory. | Answered |
| Q34 | Ambiguity | Judge trigger and model? | Judge runs only when `expected_output` is provided; `--judge-model`/`SKILLVET_LLM_JUDGE_MODEL` override the execution model, defaulting to `--model`. | Answered |
| Q35 | Ambiguity | What skill content does the execution model receive? | Full review bundle (manifest + capped content) in the system message. | Answered |
| Q36 | Ambiguity | Case error handling and output detail? | Continue remaining cases; provider/input error recorded on the case with exit 3 precedence; JSON includes model output, assertion results, and judge result/reason. | Answered |

| Q37 | Ambiguity | Phase 1 scope? | Implement all three Phase 1 roadmap items: research-guided lint heuristics, review prompt v2 rubrics, and eval metrics. | Answered |
| Q38 | Ambiguity | Review v2 rubric compatibility? | Keep the existing six rubric IDs in order and append five new rubric IDs; bump prompt version to `2` to invalidate cache; license review remains excluded. | Answered |
| Q39 | Ambiguity | Eval metrics output shape? | Add per-case aggregate `usage` (`prompt_tokens`, `completion_tokens`, `total_tokens`) and `duration_ms` to JSON case results; keep human output unchanged. | Answered |

| Q40 | Ambiguity | Repeat trial pass rule? | `--runs N` with all runs passing by default (`--pass-threshold` default `1.0`, configurable `0 < T <= 1`); report per-case pass rate and aggregate stats. | Answered |
| Q41 | Ambiguity | Paired mode comparison and exit semantics? | `--paired` compares with skill vs without skill; exit `1` if any with-skill case fails or regresses; regressions reported with deltas/gains. | Answered |
| Q42 | Ambiguity | Output shape for new modes? | Preserve default single-run JSON/human output unchanged; extend JSON for new modes with `runs`, `pass_rate`, `paired`, `summary`, `assertion_hygiene`; extend human output only when `--runs > 1` or `--paired`. | Answered |

| Q43 | Ambiguity | Trigger evaluation command shape? | Separate `skillvet trigger <path>` command; default `<skill>/evals/triggers.json` with `--evals` override. | Answered |
| Q44 | Ambiguity | Trigger scoring? | Positive (`should_trigger: true`) passes when trigger rate >= T; negative passes when trigger rate < T; default T=0.5; report per-case/group/split rates. | Answered |
| Q45 | Ambiguity | Verification scripts? | Case `verify` argv executed without a shell only with explicit `--allow-verify-scripts`; cwd skill root, stdin model output, exit 0 pass, capture stdout/stderr/exit. | Answered |
| Q46 | Ambiguity | Blind version comparison? | Separate `skillvet compare <current> <baseline>` using eval cases, deterministic anonymous A/B labels, judge returns `{winner:A|B|tie,reason,evidence}`, mapped back to current/baseline/tie. | Answered |

## Assumptions (not asked, made explicit)

| ID | Assumption | Rationale |
|----|------------|-----------|
| A1 | No NFKC normalization; name and directory basename are compared exactly. | Spec does not mention normalization; ASCII-only names make it moot. |
| A2 | `metadata` values must be YAML strings; numbers/bools/null/sequences/mappings are errors (no coercion). | Spec says "map from string keys to string values". |
| A3 | `license` may be any string including empty; `allowed-tools` may be any string including empty. | Spec states no length/non-empty constraint for these fields. |
| A4 | `compatibility` must be 1–500 characters (zero-length is invalid; whitespace-only is valid). | Spec says "1-500 characters if provided". |
| A5 | Markdown body may be empty. | Spec's minimal example has frontmatter only and body has "no format restrictions". |
| A6 | Subjective recommendations (description "what and when", recommended body sections, script quality, whether `compatibility` is necessary) are not checked. | Not deterministically testable without false positives; listed as non-goals. |
| A7 | File-reference detection covers Markdown inline/reference links/images, autolinks, HTML `<a href>`/`<img src>`, inline code spans, and single-token code-block lines; bare prose paths outside those constructs are not interpreted. | Deterministic Markdown AST extraction. |
| A8 | Token estimate is `floor(rune_count(body) / 4)`. | Exact model tokenization is unavailable; documented heuristic. |
| A9 | `skill-md-too-many-lines` counts only the Markdown body lines after CRLF→LF normalization; frontmatter lines are excluded; a trailing newline does not add an empty line. | Body is what the agent loads on activation; frontmatter is metadata. |
| A10 | `--version` is a root-level flag; version string is `0.1.0` (overridable at build time). | Simple, testable contract. |
| A11 | Help/version output is never colored; color applies only to validation report labels. | Keeps help stable and script-friendly. |
| A12 | UTF-8 BOM is not stripped; file must start with `---`. | Spec-literal; BOM is non-goal. |
| A13 | YAML duplicate mapping keys are invalid YAML. | Ambiguous/duplicate metadata is a configuration error. |
| A14 | Paths are cleaned to absolute paths for reading and directory-name comparison; symlinks are not resolved. | Predictable parent directory name for `.` and relative paths. |
| A15 | `--json` with `-q` still prints JSON; `-q` only suppresses human stdout. | Machine output must remain available. |
| A16 | Path-like token definition for inline code and code-block lines: single token, no whitespace, not starting with `-`, chars `[A-Za-z0-9._/-]`, contains `/` or has a file extension `\.[A-Za-z][A-Za-z0-9]{0,7}`. | Low-false-positive deterministic extraction. |
| A17 | Referenced Markdown files are `.md` or `.markdown` (case-insensitive) existing inside the skill root; non-Markdown targets are never parsed. | Avoids parsing scripts/assets as Markdown. |
| A18 | Unreadable referenced Markdown files are skipped without an additional warning. | Reading failures beyond missing targets are not specified; keeps traversal safe. |
| A19 | Reference warning dedupe key is `(code, source, target)`; referenced-file size warnings are emitted once per file on first entry. | Deterministic and useful when multiple files reference the same target. |
| A20 | Lint heuristic thresholds are fixed defaults in this version: description <40 chars, >8 level-1/2 sections, known script extension list, 80-rune evidence truncation. | Testable, deterministic first version; config can come later. |
| A21 | Lint prerequisite failures (path/SKILL.md/parse) print to stderr, omit that path from results, continue other paths, and exit 3. Field-level validation errors do not block linting. | Lint needs a parseable document; keeps validation and lint responsibilities separate. |
| A22 | Description heuristics are skipped when `description` is absent, non-string, empty, or whitespace-only. | Field validation owns missing/invalid description errors. |
| A23 | Script heuristics scan all regular files under `scripts/` recursively; executable-bit check skipped on Windows; unreadable files skip content rules. | Matches scripts/ convention; safe read-only behavior. |
| A24 | Reference focus reuses R10 extraction/traversal and does not duplicate size/chain warnings. | Keeps validate as the home for reference hygiene warnings. |
| A25 | Empty/whitespace-only body emits only `body-empty` and skips other body-structure heuristics. | Avoids four noisy findings for an empty body. |
| A26 | Lint findings dedupe by `(code, evidence)` within a path; order is description, body, scripts (sorted path), reference focus (DFS document order). | Deterministic output. |
| A27 | Audit skills are sorted by cleaned absolute path for analysis; display labels keep the first supplied path; finding `skills` are sorted display paths. | Deterministic output independent of argument order. |
| A28 | Audit description tokenization drops the explicit stopword list; similarity threshold is Jaccard >= 0.6 with at least 3 tokens per description. | Simple deterministic lexical collision heuristic. |
| A29 | Audit trigger markers are `use this skill when`, `use when`, `whenever`, `when`, `use this skill for`, `use for`, `use to`; phrases stop at `.`, `!`, `?`, `;`, newline; require >=2 non-stopword tokens. | Deterministic trigger-overlap heuristic. |
| A30 | Audit metadata conflicts require string keys/values and at least two distinct values across skills; identical values do not warn. | Avoids false positives on shared values like version. |
| A31 | Audit findings dedupe by `(code, evidence, skills)`; group order is duplicate-name, metadata-key-conflict, description-duplicate, description-similar, duplicate-trigger-phrase. | Deterministic ordering. |
| A32 | Audit prerequisite failures print stderr errors, omit failed skills, continue others, and exit 3 (precedence over strict 1). Field validation errors do not block auditing. | Consistent with lint; keeps validation separate. |
| A33 | Audit `--strict` is local to `audit` and order-independent after the `audit` subcommand; persistent flags work before/after the subcommand. | Matches lint flag semantics. |
| A34 | Audit labels in messages use declared non-empty `name` when present, otherwise display path. | Human-readable and deterministic. |
| A35 | `review` accepts exactly one skill directory path; missing/extra args are usage errors. | Keeps human summary (`review: ok` / `review: N findings`) unambiguous and limits token cost. |
| A36 | Base URL/model flags override env; API key file overrides env; no Authorization header when no key. | Standard precedence and clig.dev secret handling. |
| A37 | Missing base URL/model is exit 2; unreadable API key file is exit 3; provider failures are exit 3. | Configuration vs input/provider error mapping. |
| A38 | Endpoint appends `/chat/completions` unless base URL already ends with it; request temperature 0; default timeout 60s configurable via `--timeout`. | OpenAI-compatible compatibility and reproducibility. |
| A39 | Bundle caps: 65,536 bytes/file, 262,144 bytes total; UTF-8 rune-boundary truncation; text = valid UTF-8 without NUL; manifest includes all regular files sorted. | Bounded context, deterministic bundle. |
| A40 | Prompt version `1`; rubric IDs: description-what-when, body-sections, compatibility-necessity, script-quality, reference-focus, split-advice; license excluded. | Matches agreed semantic review scope. |
| A41 | Response content must be strict JSON object with `findings` array; unknown extra fields ignored; unknown rubric/severity/confidence or empty evidence/suggestion is error. | Validates untrusted model output deterministically. |
| A42 | Findings dedupe by `(rubric_id,severity,confidence,evidence,suggestion)` and sort by rubric order then evidence, suggestion, severity, confidence. | Deterministic output regardless of model ordering. |
| A43 | Cache dir `$XDG_CACHE_HOME/skillvet/review` else `$HOME/.cache/skillvet/review`; disabled if neither set; key SHA-256 of prompt version/model/normalized base URL/bundle JSON; corrupt entries treated as misses; write errors ignored. | Reproducible, best-effort cache. |
| A44 | Review human finding lines display the finding severity (`warning` or `info`) as the label; JSON includes severity. | Reflects response schema while matching confirmed warning format. |
| A45 | Eval manifest unknown fields (top-level, case, assertion) are errors; `cases` must be non-empty; case IDs unique; each case needs non-empty `assertions` or `expected_output`. | Strict schema catches typos and avoids vacuous cases. |
| A46 | Eval assertions run in manifest order against raw output; all must pass; judge runs whenever `expected_output` exists and execution succeeded, even if assertions fail; case passes only if both pass. | Deterministic grading first; judge gives expected-output judgment even when assertions already failed. |
| A47 | Eval input files are resolved relative to the manifest directory; absolute/lexically escaping paths rejected; must be readable regular UTF-8 text without NUL; per-file cap 65,536 bytes and total cap 262,144 bytes per case, truncated on UTF-8 rune boundary; per-case input errors are recorded and remaining cases continue. | Safe, bounded, consistent with review bundle caps; case-level errors should not discard other cases. |
| A48 | Execution bundle uses V3 rules but excludes the resolved eval manifest and resolved case input files from both manifest and content. | Prevents leaking expected outputs, assertions, or input files as skill content. |
| A49 | Execution system message is an instruction to complete the task using the skill bundle followed by the bundle JSON; user message is compact JSON `{"prompt","input_files"}`; judge user message is compact JSON `{"prompt","expected_output","actual_output"}`. | Deterministic prompt envelopes; no absolute paths or grading metadata sent to execution. |
| A50 | Judge response must be strict JSON object with required boolean `passed`, non-empty `reason`, and non-empty `evidence`; unknown fields ignored; invalid JSON/schema is a case error. | Validates untrusted judge output deterministically. |
| A51 | Eval JSON case schema is `{id, passed, output, assertions, judge, error}` with `judge` object or null and `error` always a string (`""` on success); assertions array items `{type,value,passed}`. | Stable machine-readable schema with full output and reasons. |
| A52 | Eval never caches; every invocation calls provider for each executed request; no filesystem writes. | Evaluation must reflect current model behavior, not stale cache. |
| A53 | Manifest parse/schema errors abort before provider calls with exit 3; config errors exit 2; per-case input/provider/judge errors continue and exit 3 takes precedence over case failures 1. | Prevents spend on invalid manifests and gives complete diagnostics. |
| A54 | Default manifest path is `<skill>/evals/evals.json`; relative `--evals` resolves against cwd; input files resolve against manifest directory. | Conventional location plus explicit override. |
| A55 | Eval execution is single-turn with temperature 0, no tools, no script execution; only the text bundle is sent. | Keeps eval deterministic, safe, and within scope. |
| A56 | Human output prints every case (`pass`/`fail`/`error`) in manifest order with failure reasons and error messages; full raw output is in JSON only. | Human summary stays concise; JSON preserves diagnostics. |
| A57 | Input-file `truncated` is true when any bytes were omitted due to per-file or total caps; empty files are not marked truncated. | Explicit truncation signal. |
| A58 | Eval manifest requires at least one case and at least one grading criterion per case. | Avoids meaningless evals and vacuous passes. |
| A59 | Judge model precedence: `--judge-model` > `SKILLVET_LLM_JUDGE_MODEL` > execution model. | Predictable override behavior. |
| A60 | Eval pre-case exit-3 errors with `--json` print `{"results":[]}`; exit-2 config/usage errors print nothing to stdout; JSON is never colored and unaffected by `-q`. | Consistent machine-output contract and stdout/stderr separation. |
| A61 | Lint grounding/verification/recovery use case-insensitive ASCII alphanumeric word-token prefix matching with the documented stem sets; this avoids substring false positives such as `data` inside `metadata`. | Deterministic, low-false-positive keyword matching. |
| A62 | `reference-missing-load-guidance` is emitted once per skill only when at least one existing referenced Markdown file is traversed and `SKILL.md` lacks load cues (`read`, `load`, `consult`, `when`, `whenever`, `before`, `after`, `if`, `need`, `detail`); evidence is `body: no reference load guidance`. | Conditional loading guidance only matters when references exist; single skill-level finding avoids noise. |
| A63 | All Phase 1 lint findings have confidence `low` and are advisory; body-empty short-circuits all new body heuristics; ordering is L4.2–L4.8 then L6.1/L6.2 per file then L6.3 once. | Matches roadmap guardrails and deterministic lint ordering. |
| A64 | Review prompt version `2` preserves existing six rubric IDs first and appends `grounding-verification`, `scope-coherence`, `trigger-precision`, `recovery-gotchas`, `reference-load-guidance` in that order; existing finding schema unchanged. | Backward-compatible rubric extension with clean cache invalidation. |
| A65 | Eval `usage` is the sum across execution and judge calls for the case; missing/non-numeric usage fields default to zero. `duration_ms` measures whole case processing and is non-negative. | Per-case metrics are sufficient for Phase 1 and avoid schema churn. |
| A66 | Lint, review, and eval human output and exit contracts are unchanged; only JSON output gains the eval metrics fields and new lint codes/review rubrics. | Preserves existing CLI contracts while enabling richer machine output. |
| A67 | Phase 1 adds no new CLI flags or commands. | Keeps scope focused; metrics and rubrics use existing invocation paths. |
| A68 | Extended output mode is enabled iff `--runs > 1` or `--paired`; explicit `--runs 1` without `--paired` uses default output. | Keeps default single-run output exactly backward compatible. |
| A69 | `--runs` defaults to `1` and must be an integer `>= 1`; `--pass-threshold` defaults to `1.0` and must satisfy `0 < T <= 1`; invalid values are usage errors exit `2`. | Predictable repeat-trial configuration. |
| A70 | Per case, runs execute sequentially; when paired, each run index executes with-skill then without-skill. Input files and bundle are prepared once per case. | Deterministic call order and bounded prep work. |
| A71 | For repeat trials, case-level `output`/`assertions`/`judge` come from the last run; `error` is the first non-empty run error; `duration_ms` and `usage` are summed across runs. Any run error makes the case fail and causes exit `3`. | Keeps existing case fields meaningful while exposing full run detail. |
| A72 | Without-skill paired runs use system prompt `You are an AI agent completing a task. Answer the user's request. Return only the final answer.` and send no skill bundle. `delta = with_rate - without_rate`; `regression = without.passed && !with.passed`; `gain = with.passed && !without.passed`; paired case `passed = with.passed && !regression`. | Clean no-skill control and explicit gain/regression semantics. |
| A73 | Extended `summary` reports case/run counts, pass rate, total duration/usage; paired summary adds per-side summaries, delta, regressions, gains. `error_cases` counts non-empty case errors; `failed_cases` counts non-error non-passing cases; `failed_runs` counts non-error non-passing runs. | Deterministic aggregate reporting. |
| A74 | Assertion hygiene entries follow manifest case/assertion order; counts aggregate all runs in both paired sides; status is `unverifiable` when passed+failed == 0, `always_pass` when passed>0/failed=0/errors=0, `always_fail` when failed>0/passed=0/errors=0, else `mixed`. | Directly implements always-pass/always-fail/unverifiable analysis. |
| A75 | Extended human output adds `(passed/total runs)` or `(with w/N, without wo/N[, regression])` markers and an assertion-hygiene summary line when assertions exist; default human output and pre-case JSON `{"results":[]}` remain unchanged. | Human diagnostics for new modes without changing default contracts. |
| A76 | Trigger default manifest is `<skill>/evals/triggers.json`; `--evals` override resolves relative to cwd; trigger requests include only frontmatter name/description (empty if absent/non-string) and query; no body/references/scripts/absolute path. | Matches metadata-only activation stage and keeps prompts bounded. |
| A77 | Trigger manifest strict schema: required non-empty `cases`; case `id` non-empty unique, `query` non-empty, `should_trigger` required bool, optional `split` in `train|validation`; unknown fields are errors. | Consistent strict manifest validation with eval. |
| A78 | Trigger provider config matches eval (base URL/model/API key/timeout, env fallbacks, no cache/judge/paired); `--runs` default 1, `--pass-threshold` default 0.5 with `0 < T <= 1`; positive passes rate >= T, negative passes rate < T. | Directly implements labeled trigger evaluation with default 0.5 threshold. |
| A79 | Trigger response must be strict JSON with required boolean `trigger` and non-empty `reason`; invalid JSON/schema/provider failure is a run error; any run error fails the case and exits 3. | Deterministic validation of untrusted model output. |
| A80 | Trigger JSON summary includes case/run counts, positive/negative rates and pass counts, and `splits` entries in order `train`, `validation`, `unsplit` for splits with cases; trigger human output shows per-case triggered/runs and positive/negative/split markers. | Deterministic activation reporting and train/validation stats. |
| A81 | Eval case `verify` is optional non-empty argv string array; unknown fields remain errors. `--allow-verify-scripts` defaults false; any verify present without it is a config error exit 2 before provider calls. | Explicit opt-in preserves default no-script-execution safety. |
| A82 | Verification runs via argv without a shell, cwd skill root, stdin raw model output, inherited env plus `SKILLVET_CASE_ID`, timeout `--timeout`; stdout/stderr capped at 65,536 bytes; exit 0 pass, nonzero failure, start/timeout error is a run error exit 3. | Bounded, shell-free verification with clear failure semantics. |
| A83 | Verification result `{command,passed,exit_code,stdout,stderr,error}` appears on run/case when verification ran, omitted otherwise; run passes iff assertions+verify+judge pass; verify failure reason `verify failed: exit code <N>`; runs/paired execute verify per run/side; assertion hygiene unchanged. | Keeps default output unchanged and integrates verification into pass rules. |
| A84 | `compare` accepts current and baseline skill dirs; manifest defaults to current skill's `evals/evals.json` with `--evals` override; same manifest/input schema as eval; `verify` fields are ignored (never executed); no cache. | Reuses eval case definition while keeping comparison read-only/safe. |
| A85 | Compare provider config matches eval including `--judge-model` defaulting to execution model; flags/env/exit validation same as eval. | Consistent provider behavior across LLM commands. |
| A86 | Compare executes current then baseline per case with their own skill bundles and the same user message; each side records output, assertions, passed (no error and all assertions pass), duration_ms, usage. | Deterministic per-side execution and assertion reporting. |
| A87 | Blind judge labels by case index parity: even index A=current/B=baseline, odd index A=baseline/B=current; mapping never sent to judge; judge payload includes prompt, outputs, optional expected_output and no skill names/paths/version labels; response strict JSON `{winner:A|B|tie,reason,evidence}` with non-empty reason/evidence. | Reduces position bias while keeping version identity hidden. |
| A88 | Compare maps winner back to current/baseline/tie; execution or judge errors set case error and winner `""`; summary reports total_cases/current_wins/baseline_wins/ties/error_cases. | Clear per-case and aggregate comparison outcomes. |
| A89 | Compare exits 0 when comparison runs without errors regardless of wins/ties, 2 usage/config, 3 input/provider/judge error; pre-case exit-3 JSON prints `{current,baseline,cases:[],summary:zeros}`; exit-2 prints nothing to stdout. | Comparison is a report; errors are explicit and non-zero. |
| A90 | Trigger and compare help/root/concise help list their commands/flags/env/exit codes/URL; eval help lists `--allow-verify-scripts`; color/quiet rules follow existing commands; no new network calls in validate/lint/audit. | Consistent CLI quality and backward compatibility. |

## Follow-up 10 clarifications

| ID | Type (inconsistency / ambiguity / incompleteness) | Question | Answer | Resolution |
|----|---------------------------------------------------|----------|--------|------------|
| Q47 | Ambiguity | Does Phase 1 add a user-facing CLI/config surface? | No; library core only. Add reusable customization types and wire them through existing LLM operations without new CLI flags or env loading. | Answered |
| Q48 | Ambiguity | How are headers and request extensions represented? | One combined customization value containing global headers, global request extensions, and per-model overrides. | Answered |
| Q49 | Ambiguity | Does null delete inherited fields during deep merge? | No; plain merge. Objects merge recursively; arrays and scalars replace; null is an ordinary JSON value. | Answered |
| Q50 | Ambiguity | When are invalid customizations rejected? | Fail before provider calls with a clear error naming the offending field; no partial request stream. | Answered |

## Follow-up 10 assumptions

| ID | Assumption | Rationale |
|----|------------|-----------|
| A91 | Phase 1 is library-core only; no CLI flag, environment variable, config file, help text, or user-visible output changes. | Matches clarified scope and preserves Phase 2 separation. |
| A92 | The combined customization value has global headers and request extensions plus per-model header and request overrides; absent values mean no customization. | Keeps one provider-neutral value for transport metadata and body extensions. |
| A93 | Effective headers merge global then per-model; effective request extensions merge global then per-model. Object maps merge recursively, arrays and scalars replace, and null does not delete. | Directly implements clarified plain deep-merge semantics. |
| A94 | Per-model selection uses exact equality against the effective model name actually sent (`Model` or judge `JudgeModel`); no wildcards or aliases in Phase 1. | Predictable and avoids hidden provider semantics. |
| A95 | Custom header names are case-insensitive for reserved/sensitive checks and duplicate-case conflicts within one layer; names/values must be non-empty HTTP token/value text without CR/LF. | Prevents header injection and ambiguous configuration. |
| A96 | Reserved request fields are rejected at the top level only (`model`, `messages`, `temperature`, `stream`); nested fields may use those names. | Protects protocol-critical fields without over-constraining payloads such as `provider.plugins`. |
| A97 | Customization does not change review cache keys, cache hits/writes, Pi behavior, output schemas, or exit contracts in Phase 1. | Cache-key integration is explicitly Phase 2; CLI behavior is unchanged. |

## Follow-up 11 clarifications

| ID | Type | Question | Answer | Resolution |
|----|------|----------|--------|------------|
| Q51 | Ambiguity | Config shape? | Explicit JSON with `baseUrl`, `model`, `judgeModel`, `timeout`, `headers`, `request`, and `models`; reject unknown fields and API keys; no auto-discovery. | Answered |
| Q52 | Ambiguity | Missing/malformed header interpolation? | Fail closed on missing or empty variables and malformed references; support `$$` for a literal dollar; never execute `!command`. | Answered |
| Q53 | Ambiguity | Previous review cache entries? | Invalidate all old keys; old files remain untouched and are not reused. | Answered |
| Q54 | Incompleteness | Environment timeout override? | Add `SKILLVET_LLM_TIMEOUT`; `--timeout` > env > config > 60s. | Answered |
| Q55 | Ambiguity | Config failure exit codes? | Invalid config exits 2; config-file I/O failures exit 3 with existing command-specific JSON shapes. | Answered |
| Q56 | Security | Provider error bodies may echo credentials or request data; suppress them? | Omit all provider HTTP error bodies, including without config; retain operation and HTTP status. | Answered |

## Follow-up 11 assumptions

| ID | Assumption | Rationale |
|----|------------|-----------|
| A98 | `--llm-config` takes precedence over `SKILLVET_LLM_CONFIG`; without either no config file is read. Paths resolve against the working directory. | Explicit opt-in and predictable path behavior. |
| A99 | Config is a UTF-8 JSON object; known connection fields are nonempty strings and timeout is a positive Go duration string; headers are string-to-string objects, request is an arbitrary JSON object, and each models entry has only headers/request objects. Unknown structural fields, duplicate JSON keys and invalid types are errors. Omitted fields default empty; explicit null is invalid for structural fields but allowed inside request extensions. | Catches typos and ambiguous config without restricting provider payloads. |
| A100 | CLI flags override nonempty environment variables, which override config, then built-in defaults; explicit nonpositive timeout is invalid and cannot fall back. Judge model defaults to the effective execution model if not specified. API-key-file overrides API-key env; neither key nor key-file may be declared in config. | Aligns with Q51/Q54 and existing authentication contracts. |
| A101 | Header interpolation recognizes `$NAME` and `${NAME}` for shell-style ASCII variable names, and `$$` for a literal dollar. Empty/unset variables and malformed references fail; expansions are nonrecursive; `!command` is literal and is never executed. Expanded headers must pass existing HTTP header validation. | Fail-closed, portable, and non-executing. |
| A102 | Config is validated before provider calls, including all model overrides even if unused; config diagnostics identify fields but never include values, headers, secrets, or full request bodies. | Avoids partial operations and secret disclosure. |
| A103 | Model-level headers override global headers case-insensitively, preserving Phase 1's intended precedence despite casing differences. | HTTP field names are case-insensitive; current resolver incorrectly retains both spellings. |
| A104 | Review cache keys include a version marker, existing prompt/model/base URL/bundle components, and canonical effective request extensions and case-normalized custom headers; API keys are excluded. Old keys are not read. Equivalent effective settings produce the same key; changed effective settings miss. | Prevents reuse across incompatible requests while honoring Q53. |
| A105 | No config path means no file access. A config-file I/O error emits the command's existing pre-case exit-3 JSON shape when `--json` is selected; invalid config/env returns 2, prints a diagnostic to stderr, and leaves stdout empty. | Aligns with Q55 and existing output contracts. |

## Follow-up 12 clarifications

| ID | Type | Question | Answer | Resolution |
|----|------|----------|--------|------------|
| Q57 | Ambiguity | Thinking-level CLI/config surface? | Add `--thinking-level` plus `SKILLVET_LLM_THINKING_LEVEL` env fallback and config `thinkingLevel` default; flag > env > config > unset. | Answered |
| Q58 | Ambiguity | How does a level affect the request? | Native global/per-model `thinkingLevels` maps of level → arbitrary request extensions; no built-in provider-specific field. | Answered |
| Q59 | Ambiguity | Allowed levels/default behavior? | `off`, `minimal`, `low`, `medium`, `high`, `xhigh`, `max`; unset means no overlay; selected level with no matching overlay leaves the base request unchanged. | Answered |
| Q60 | Ambiguity | Merge/application scope? | Base global → base model → global level overlay → model level overlay; applies to execution and judge calls; cache key uses effective request. | Answered |

## Follow-up 12 assumptions

| ID | Assumption | Rationale |
|----|------------|-----------|
| A106 | Thinking-level names are exact lowercase values from the seven-level set; no aliases or case folding. | Consistent with Pi levels and deterministic config validation. |
| A107 | Global config `thinkingLevels` and each model override's `thinkingLevels` map allowed level names to JSON request objects; unknown level keys, nulls, wrong types, and reserved request fields are config errors. | Strict schema catches typos before provider calls. |
| A108 | Per-level overlays affect request extensions only, never headers or connection settings. | Thinking levels control model request behavior, not transport/auth. |
| A109 | Merge order is global base request, model base request, global selected-level request, model selected-level request; existing object/array/scalar/null merge semantics apply. | Extends Phase 1/2 deterministic merge rules. |
| A110 | If selected level has no global/model overlay, the effective request is the base request; if no level is selected, no overlay is applied even when configured. | Matches clarified no-implicit-default behavior. |
| A111 | Invalid flag/env/config levels exit `2` with empty stdout and stderr diagnostics; config I/O remains exit `3`; config validation checks all defined level overlays including unused models/levels. | Preserves existing config error contracts. |
| A112 | Thinking-level request overlays are applied to every LLM operation (review, eval execution/judge, trigger, compare sides/judge); selected model-level overlays use the actual request model independently. | Consistent with existing customization model selection. |
| A113 | Review cache keys continue to hash the effective request after thinking overlays; no separate level field is required, so identical effective requests share a cache entry. | Cache isolation follows effective request semantics. |
| A114 | Help/docs identify `--thinking-level` and `SKILLVET_LLM_THINKING_LEVEL`; no Pi import/runtime features are added and Pi files are never read. | Implements the requested non-Pi Phase 4 scope. |
