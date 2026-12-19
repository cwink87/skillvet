# LLM configuration reference

Use this reference when configuring shared provider defaults, custom headers, request extensions, or review cache behavior for `review`, `eval`, `trigger`, and `compare`.

## Source and precedence

- `--llm-config <file>` loads an explicit UTF-8 JSON object; if absent, a nonempty `SKILLVET_LLM_CONFIG` supplies the path. Paths resolve from the current working directory; there is no automatic discovery.
- Connection precedence: explicit CLI flag > corresponding nonempty environment variable > config file > built-in default. Variables are `SKILLVET_LLM_BASE_URL`, `SKILLVET_LLM_MODEL`, `SKILLVET_LLM_JUDGE_MODEL`, and `SKILLVET_LLM_TIMEOUT` (positive Go duration). Timeout defaults to `60s`; `--judge-model`/`judgeModel` defaults to the effective execution model.
- `--api-key-file` (trimmed content) > `SKILLVET_LLM_API_KEY`. API-key fields are rejected in config; secrets are never accepted as flags or logged.
- Invalid explicit flags, environment values, or config exit `2` with empty stdout and a stderr diagnostic. Missing/unreadable config files exit `3` and use the command's normal pre-case JSON shape with `--json`. Both happen before provider calls.

## Config schema

```json
{
  "baseUrl": "https://openrouter.ai/api/v1",
  "model": "openrouter/auto",
  "judgeModel": "openrouter/auto",
  "timeout": "60s",
  "headers": {
    "HTTP-Referer": "https://example.com",
    "X-Title": "$APP_TITLE"
  },
  "request": {
    "provider": {"allow_fallbacks": true, "data_collection": "deny", "zdr": true},
    "plugins": [{"id": "auto-router"}]
  },
  "models": {
    "openrouter/auto": {
      "headers": {"X-Route": "model-value"},
      "request": {"provider": {"sort": "price"}}
    }
  }
}
```

- Structural fields are optional `baseUrl`, `model`, `judgeModel`, `timeout` (nonempty strings; timeout is a positive duration string), `headers` (string map), `request` (arbitrary JSON object; numbers preserved, `null` ordinary), and `models` (model name to object with only `headers` and `request`).
- Reject duplicate JSON keys, unknown structural fields, wrong types, structural nulls, empty required strings, API-key fields, reserved top-level request fields (`model`, `messages`, `temperature`, `stream`), and sensitive headers (`Content-Type`, `Authorization`, case-insensitive). Nested request fields with reserved names are allowed.
- Custom header names/values must be valid HTTP token/value text without CR/LF; case-insensitive duplicate header names are rejected within a layer.

## Merge and model selection

- Effective headers and request extensions merge global then exact-model override. Objects merge recursively; arrays and scalars replace; `null` never deletes an inherited field. Model headers override global headers case-insensitively.
- Model overrides match the exact model name actually sent. Execution and judge calls select independently; compare applies the execution model's effective settings to both sides.
- Config is validated completely before any provider call, including unused model overrides.

## Header interpolation

- Header values expand `$NAME`, `${NAME}`, and `$$` (literal dollar) from the process environment. Names use ASCII identifier syntax (`[A-Za-z_][A-Za-z0-9_]*`).
- Missing or empty variables and malformed references are config errors. Expansion is single-pass/nonrecursive.
- Body values are never expanded. Values beginning with `!` are literal and never executed as commands.
- Expanded headers must still pass HTTP header value validation.

## Errors and cache

- Provider HTTP errors report only the operation and status code; untrusted provider response bodies are omitted from all LLM command errors.
- Diagnostics identify fields/layers without printing header values, request bodies, or credentials.
- Review cache keys include cache-key version, prompt version, model, normalized base URL, bundle JSON, canonical effective custom headers (lowercased names), and canonical effective request extensions. API keys and unused model overrides do not affect keys. Pre-customization cache keys are ignored; `--no-cache` disables cache reads/writes.
