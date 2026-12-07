### By tool

#### GitHub Copilot

- `sync` writes `${NAME}` references in MCP `env`, `headers` and `args` instead of leaving the key or server out: as `${NAME}` in the Copilot CLI files and as `${env:NAME}` in `.vscode/mcp.json`. `import copilot` reads both forms back (#4885).
