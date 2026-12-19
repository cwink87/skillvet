# NOTES

Various information, data, and ideas.

## Future Ideas

- [ ] Extensions / Plugin layer.

  - External command plugins receiving a JSON context (skill path, metadata, body, references) and returning JSON findings.
  - A documented finding schema with severity/confidence/evidence/source.
  - Optional adapters for existing tools (`markdownlint`, `shellcheck`, `ruff`, etc.) invoked only when configured.

## LLM Request Configuration (Phase Roadmap)

Goal: allow provider-neutral connection, header, and request-body customization for all LLM commands—for example, carrying OpenRouter routing and plugin settings from Pi—without hard-coding provider-specific behavior.

- [x] **Phase 1 — request customization core**
  - Extend shared LLM options with custom headers and request-body extensions applied in `postChatCompletion` for `review`, `eval`, `trigger`, and `compare`.
  - Support config-level defaults plus per-model overrides; deep-merge objects and replace arrays.
  - Reject reserved request fields (`model`, `messages`, `temperature`, `stream`) and sensitive headers (`Content-Type`, `Authorization`).
  - Select model overrides by the effective model name; ensure execution/judge models use their own settings and compare stays symmetric.
- [x] **Phase 2 — config loading, precedence, and caching**
  - Add `--llm-config <file>` with `SKILLVET_LLM_CONFIG` fallback.
  - Define precedence: CLI connection flags > environment > explicit config > defaults.
  - Support `$ENV`/`${ENV}` interpolation in custom headers; keep API keys in `--api-key-file` or environment variables; do not execute `!command` values by default.
  - Include a canonical hash of effective request extensions and provider-affecting custom headers in the review cache key (exclude API keys); never log request bodies, headers, or credentials.
- [ ] **Phase 3 — Pi importer**
  - Add `skillvet config import-pi` reading `~/.pi/agent/models.json` (or a supplied path) and generating/updating native `skillvet` config.
  - Translate only supported fields: `baseUrl`, provider/model `headers`, `compat.openRouterRouting` → top-level `provider`, and `samplingParams`/applicable `modelOverrides` → merged request fields.
  - Ignore Pi metadata with no request effect (`cost`, `contextWindow`, `maxTokens`, `input`, `promptCache`, catalog caches).
  - Skip literal API keys and `!command` values by default; preserve environment references; report imported and skipped fields.
- [x] **Phase 4 — thinking level support (Pi runtime skipped)**
  - Add explicit `--thinking-level` / `SKILLVET_LLM_THINKING_LEVEL` / config `thinkingLevel` support with native global/per-model `thinkingLevels` request overlays for `off`, `minimal`, `low`, `medium`, `high`, `xhigh`, and `max`; no implicit thinking default.
  - Merge overlays after base global/model request extensions (base global → base model → global level → model level), apply to execution/judge calls, and include effective requests in review cache keys.
  - Pi-specific runtime options (`--from-pi`/`--pi-models`), Pi imports, and Pi thinking defaults are intentionally skipped.
  - Add tests for validation, merge/precedence, reserved fields, model matching, CLI/config behavior, cache invalidation, and secret redaction.
