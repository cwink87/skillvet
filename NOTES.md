# NOTES

## Potential Future Features

### Extensibility / plugin layer

For domain-specific or organizational checks:

- External command plugins receiving a JSON context (skill path, metadata, body, references) and returning JSON findings.
- A documented finding schema with severity/confidence/evidence/source.
- Optional adapters for existing tools (`markdownlint`, `shellcheck`, `ruff`, etc.) invoked only when configured.
