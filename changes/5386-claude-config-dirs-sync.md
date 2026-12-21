### By tool

#### Claude Code

- `sync --scope user` writes the `claude` target to every folder in the home config's `claude-config-dirs`, so two accounts get the same instructions, agents, skills, hooks, settings and MCP servers. When a folder leaves the list, the next sync removes what it wrote there (#5386).
- A waiting mailbox message shows the delivery setup of the receiving session's own account (#5386).
