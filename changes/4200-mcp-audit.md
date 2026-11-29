### General

- `mcp tools` now exits 1 when a server it tried could not be listed, and ends with a count such as `1 of 3 servers could not be listed`. It still tries every server, saves the cache and prints the list first. Disabled servers and `sse` or `ws` servers do not count, and `--json` marks them with `"skipped": true` (#4200).
- `mcp tools --scope user` now prints `No MCP servers are configured.` and exits 0 when there is no user-level folder. Before, it failed with a raw `lstat` error (#4200).
- `mcp tools` no longer adds a second line, `terminate MCP process group: operation not permitted`, for a stdio server that exits before it replies on macOS. `view` and `serve` no longer show that line either (#4200).
- `mcp tools` now refuses `--timeout 0` and negative values with `--timeout must be greater than 0`. Before, every server reported `context deadline exceeded` and the cache was replaced with that. A server that runs out of time now prints `timed out after 20s; raise --timeout` (#4200).
