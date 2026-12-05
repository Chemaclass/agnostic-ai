### By tool

#### Junie

- `sync` writes a remote MCP server's `oauth` object with `clientId` and `callbackPort` to `.junie/mcp/mcp.json`, from `x-junie.oauth` or the portable `oauth`, so a provider that needs a fixed redirect port or a registered client can sign in. A `callbackPort` outside 1 to 65535 stops sync with an error, and `oauth` on a stdio server gets a note (#4674).
