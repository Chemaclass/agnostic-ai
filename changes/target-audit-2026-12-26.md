### By tool

#### Codex

- With `approvals` set to `ask`, `edits` or `yolo` in your home config, `sync --scope user` now writes `approvals_reviewer = "user"`, so Codex 0.180.0 and later do not send your approval requests to Auto-review in trusted projects (#5497).

#### OpenCode

- `sync` writes MCP permission keys with the names OpenCode gives the tools, so a `deny` or `ask` for a server or tool with a dot, a space or a similar character now matches (#5498).

#### Kilo Code

- `sync` writes MCP permission keys with the names Kilo gives the tools, so a `deny` or `ask` for a name with a dot or a space now matches, and an agent allowed one server no longer gets the tools of a server such as `github.ent` beside `github` (#5498).

#### Claude Code

- `import claude` reads the rules in a subdirectory's `.claude/rules` and keeps them limited to that directory (#5499).

#### CodeBuddy

- `sync` treats CodeBuddy as a reader of `.agents/skills`, so agents are no longer written there as skills beside it, and it notes a command CodeBuddy lists twice (#5500).
- `import codebuddy` reads skills from `.agents/skills` as well as `.codebuddy/skills` (#5501).

#### Goose

- `hook run` adds a placeholder `tool_output` to the `PostToolUse` sample payload (#5502).
