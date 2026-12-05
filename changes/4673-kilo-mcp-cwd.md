### By tool

#### Kilo

- `sync` writes a local MCP server's `cwd` to `kilo.jsonc`, from `x-kilo.cwd` or the portable `cwd`, so the server starts in the folder you set. On a remote server `cwd` has no effect, so sync leaves it out with a note (#4673).
