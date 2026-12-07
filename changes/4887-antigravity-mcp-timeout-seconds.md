### By tool

#### Antigravity

- `sync` writes an MCP server's `timeout` as `timeoutSeconds`, rounded up to whole seconds, in project and user output. `x-antigravity.timeoutSeconds` still wins, and `x-antigravity.timeout` (seconds) now also writes only `timeoutSeconds`. Lint warns on a `timeout` under 1000 ms (#4887).
