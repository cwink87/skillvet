# NOTES

## Potential Future Features

### Extensibility / plugin layer

For domain-specific or organizational checks:

- External command plugins receiving a JSON context (skill path, metadata, body, references) and returning JSON findings.
- A documented finding schema with severity/confidence/evidence/source.
- Optional adapters for existing tools (`markdownlint`, `shellcheck`, `ruff`, etc.) invoked only when configured.

## Research-guided roadmap (from docs/agent-skill-authoring-research.md)

Goal: implement all three phases while keeping `validate` deterministic and spec-focused, preserving existing command contracts, and making new behavior opt-in where appropriate. Use the established workflow (spec/plan approval, TDD, full verification, docs/spec updates).

### Phase 1 — low risk, high value

- [x] **Lint heuristics** (advisory, low confidence):
  - `body-missing-grounding` — body lacks guidance on reading/identifying inputs, files, paths, schemas, or definitions.
  - `body-missing-verification` — body lacks a validation/check/verify/test/confirm step.
  - `body-missing-recovery` — body lacks failure/fallback/recovery guidance.
  - `reference-missing-load-guidance` — references exist but `SKILL.md` does not say when/why to load them.
- [x] **Review prompt v2 rubrics** (bump prompt version to invalidate cache cleanly; keep license excluded):
  - `grounding-verification` — guidance for identifying inputs and verifying outputs.
  - `scope-coherence` — skill is one coherent unit, not too narrow or broad.
  - `trigger-precision` — description states what/when, is pushy enough, and excludes near-misses.
  - `recovery-gotchas` — failure paths, edge cases, and environment-specific gotchas.
  - `reference-load-guidance` — references are focused and have clear load triggers.
- [x] **Eval metrics**: capture provider token usage (`prompt_tokens`, `completion_tokens`, `total_tokens`) and per-case duration; add to JSON output without breaking existing fields.

### Phase 2 — evaluation depth

- [x] **Eval repeat trials**: `--runs N` with per-case pass rate and aggregate stats; define pass rule (default all runs pass or configurable threshold, e.g. `--pass-threshold`).
- [x] **Eval paired mode**: `--paired` (with skill vs without skill, or baseline/previous version) reporting per-case results, skill lift/regressions, aggregate pass rates and deltas; keep default single-run behavior unchanged.
- [x] **Assertion hygiene**: across runs/paired configurations, report assertions that always pass, always fail, or are unverifiable.

### Phase 3 — description and workflow optimization

- [x] **Trigger evaluation**: add `skillcheck trigger` command or `eval --trigger` mode with labeled cases (`query`, `should_trigger`, optional `split: train|validation`), near-miss negatives, `--runs N`, trigger rates, and pass threshold.
- [x] **Optional verification scripts**: explicit opt-in for case-level verification commands (e.g. `--allow-verify-scripts` or manifest field); document security risks and keep default no-script-execution behavior.
- [x] **Comparison/blind judging**: compare skill versions without leaking version identity to the judge.

### Guardrails / non-goals

- Keep `validate` deterministic and spec-focused; do not move subjective research heuristics into it.
- Keep new lint heuristics advisory and clearly low-confidence; never promote them to validation errors.
- Do not add LLM auto-rewriting of skills; keep `review` advisory.
- Do not add hard "ideal" line/token counts beyond the spec's stated budgets.
- Do not claim a complete security scanner; script safety remains guidance/static checks with caveats.
- Do not force the full research authoring workflow inside `skillcheck`.
- Preserve existing `validate`, `lint`, `audit`, `review`, and `eval` output/exit contracts unless a new opt-in mode or documented extension is used.
