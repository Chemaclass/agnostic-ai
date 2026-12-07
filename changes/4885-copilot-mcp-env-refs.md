### By tool

#### GitHub Copilot

- `sync` writes `${NAME}` references in MCP `env`, `headers` and `args` instead of leaving the key or server out: as `${NAME}` in the Copilot CLI files and as `${env:NAME}` in `.vscode/mcp.json`. The escape `$${NAME}` stays the literal `${NAME}` in every file. `import copilot` reads both forms back (#4885).
