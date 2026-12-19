### By tool

#### Kiro

- `sync` writes `x-kiro.requestTimeout` to servers in `.kiro/settings/mcp.json`, not only to agent files (#5357).
- `sync` keeps `oauth.resource` (a string or `false`) on Kiro MCP servers, for Microsoft Entra ID sign-in (#5358).
- `sync` and `import` keep a `{session_type: [...]}` matcher on `SessionStart` and `SessionEnd` hooks (#5359).
