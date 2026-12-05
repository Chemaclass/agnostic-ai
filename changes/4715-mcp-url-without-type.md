### General

- `sync` names an MCP server that has a `url` and no `type`, and says to add `type: http`, `sse` or `ws`. Most targets cannot write such a server, so it no longer appears in the sync summary for them, and Codex no longer gets an empty `[mcp_servers.<name>]` table, nor Copilot or OpenCode a stdio entry with no command. Grok, Kimi, Pi and Vibe keep writing its url. `lint` (LINT008) now names the missing `type` instead of asking for a `command` (#4715).
