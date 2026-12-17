# Intent Brief — skillcheck

**Status:** Confirmed by user (Round 1).

**Idea (3 sentences):**
1. What it is: `skillcheck` is a Go CLI that validates Agent Skills directories against the complete `agentskills.io` specification.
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
- Go (module path `github.com/cwink/skillcheck`).
- mise-managed toolchain and binary tools.
- CLI interface adheres to clig.dev.
- TDD: tests validate requirements/acceptance criteria and are the intent.
- Greenfield repository (only `docs/` and `.agents/` currently present).

**Open questions:** None; resolved in `clarification-log.md`.
