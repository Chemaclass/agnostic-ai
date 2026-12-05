### By tool

#### Kimi Code

- `sync` writes a project MCP entry with no command or URL as a partial override, such as `{ "enabled": false }`, instead of stopping with `requires command`. Only `enabled`, `deferred`, `enabledTools`, and `disabledTools` are allowed; `env` and `headers` still stop sync with a clear error (#4678).
