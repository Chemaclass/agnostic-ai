### By tool

#### Pi

- Sync writes an MCP server's `protocol` key to `.pi/mcp.json`, from `x-pi.protocol` or a top-level `protocol`, so a pin to the stateless `2026-07-28` revision survives. A value that is not a string stops sync with an error. Import now keeps the key under `x-pi` (#4672).
