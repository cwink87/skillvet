# Intent Brief — skillvet

**Status:** Confirmed by user (Round 1).

**Idea (3 sentences):**
1. What it is: `skillvet` is a Go CLI that validates Agent Skills directories against the complete `agentskills.io` specification.
2. Who it is for: Skill authors and CI pipelines that need fast, reliable, script-friendly validation.
3. What problem it solves: There is no standalone, clig.dev-compliant validator that checks the full spec and reports actionable diagnostics.

**Success (observable outcomes):**
- A valid skill exits `0`; an invalid skill exits non-zero with actionable, spec-referenced diagnostics.
- Every hard requirement in the agentskills.io spec has at least one failing-input acceptance test and one passing-input test.
- Human-readable output by default, structured `--json` output, `--help`/`-h`, `--version`, stdout/stderr separation, and `NO_COLOR` handling per clig.dev.
- Go toolchain and non-module binaries (`golangci-lint`) are pinned and run via mise.
- All tests express requirements/acceptance criteria (TDD), not implementation details.

**Non-goals (out of scope):**
- Judging skill effectiveness or subjective description quality beyond spec.
- Auto-fixing skills, remote registries, network calls, LLM evaluation, web documentation.
- Recursive skill discovery, stdin validation, or validating a `SKILL.md` file path directly.
- Interactive prompts or a progress UI.

**Known constraints:**
- Go (module path `github.com/cwink87/skillvet`).
- mise-managed toolchain and binary tools.
- CLI interface adheres to clig.dev.
- TDD: tests validate requirements/acceptance criteria and are the intent.
- Greenfield repository (only `docs/` and `.agents/` currently present).

**Open questions:** None; resolved in `clarification-log.md`.

---

## Follow-up 10 — LLM request customization core (Phase 1)

**Status:** Spec, plan, and implementation gate approved by user.

**Idea (3 sentences):**
1. What it is: a provider-neutral library-level customization value for custom LLM request headers and request-body fields.
2. Who it is for: `skillvet` callers and later configuration layers that need provider-specific request fields such as OpenRouter routing and plugins.
3. What problem it solves: shared LLM calls currently have a fixed body and only base URL/API key/timeout customization.

**Success (observable outcomes):**
- `review`, `eval`, `trigger`, and `compare` can apply global and model-specific custom headers and request extensions through the shared chat-completions helper.
- Effective customization is selected by the exact model name sent to the provider; execution and judge calls use their own effective settings.
- Request extensions deep-merge objects and replace arrays/scalars; null is an ordinary JSON value.
- Reserved request fields (`model`, `messages`, `temperature`, `stream`) and sensitive headers (`Content-Type`, `Authorization`) are rejected before any provider call with an error naming the offending field.
- With no customization supplied, all existing requests, outputs, cache behavior, and exit contracts remain unchanged.

**Non-goals (out of scope for this follow-up):**
- CLI flags, environment configuration, precedence, or file loading (`--llm-config`, `SKILLVET_LLM_CONFIG`).
- Environment interpolation or `$ENV`/`${ENV}`/`!command` resolution.
- Review cache-key changes; customization does not alter cache keys in this phase.
- Pi config import, provider-specific behavior, or thinking-level support.

**Known constraints:**
- Go module `github.com/cwink87/skillvet`; existing five provider call sites share `postChatCompletion`.
- TDD with requirement-driven tests; no unrelated CLI behavior changes.

**Open questions:** None; answered in `clarification-log.md` (Q47–Q50).

---

## Follow-up 11 — LLM configuration and cache isolation (Phase 2)

**Status:** Spec, plan, and implementation gate approved by user.

**Idea:** Let CLI users configure provider-neutral connection defaults, headers, and request extensions from an explicit JSON file. Resolve flags and environment variables ahead of file values, safely expand header environment references, and isolate review cache entries by effective request settings.

**Success:** All four LLM commands consume the same config and precedence rules; execution and judge model overrides reach the provider; invalid config fails before network access; cache reuse reflects effective headers and extensions; existing unconfigured behavior remains unchanged apart from intentional old-cache invalidation.

**Non-goals:** Automatic config discovery, Pi imports, provider-specific logic, shell execution, request-body environment expansion, secrets in config, thinking-level support, or changes to validate/lint/audit.

**Constraints:** Preserve existing command output and error contracts where possible; API keys remain in `--api-key-file` or `SKILLVET_LLM_API_KEY`; use TDD and approval gates.

**Open questions:** None; decisions Q51–Q55 and assumptions A98 onward are recorded in `clarification-log.md`.

---

## Follow-up 12 — Thinking level support (Phase 4, Pi runtime skipped)

**Status:** Spec, plan, and implementation gate approved by user.

**Idea:** Add provider-neutral thinking-level selection to all LLM commands using native skillvet request overlays, without importing Pi configuration or assuming provider-specific thinking fields.

**Success:** A user can select `--thinking-level` (or env/config default), define global/per-model per-level request extensions, and have the selected overlay applied to every execution/judge call with all existing validation, precedence, cache-key, and error guarantees preserved.

**Non-goals:** Pi config import, `--from-pi`/`--pi-models`, reading `~/.pi`, Pi thinking defaults, built-in provider-specific `reasoning_effort`/thinking fields, or per-level headers.

**Constraints:** Same config precedence and strict validation as Phase 2; no behavior change when no level/overlay is supplied; tests first.

**Open questions:** None; answered in `clarification-log.md` (Q57–Q60).
