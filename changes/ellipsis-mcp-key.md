### By tool

#### Ellipsis

- Sync writes the environment file's MCP servers under `mcp`, the key Ellipsis documents. It wrote `mcp_servers`.
- `x-ellipsis.environment.mcp` lists the connected integrations. `mcp_servers` still reads.
- `import ellipsis` reads an environment file that uses `mcp`. It refused the file.
