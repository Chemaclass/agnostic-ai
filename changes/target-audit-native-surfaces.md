### General

- Home sync writes `onFailure: "block"` for eligible Codex and Qwen Code command hooks that set `failClosed: true` (#4916).

### By tool

#### Amp

- Import and sync keep remote MCP transport and OAuth settings (#4929).

#### Antigravity

- Home sync merges explicitly targeted hook specs into the named definitions shared by the Antigravity IDE, CLI, and app. Home import reads those definitions with their native names (#4924).

#### Augment

- Project sync preserves disabled MCP servers without enabling them (#4917).
- Project and home sync keep the working directory for stdio MCP servers (#4928).

#### Cline

- Home sync and import support the Cline CLI MCP file and retain disabled servers (#4923).

#### CodeBuddy Code

- Import and sync keep nested project commands under the same slash command names (#4944).

#### Continue

- Import accepts `.yml` MCP blocks and reads YAML blocks in nested MCP folders (#4943).

#### Factory

- Sync writes repository review guidance for Droid CI, which reads it from the target branch (#4920).

#### GitHub Copilot

- Import and sync preserve environment references in VS Code MCP URLs (#4932).

#### Goose

- Opt in to stdio MCP servers in a Goose project plugin with `outputs.goose.mcp-file` (#4922).

#### Grok Build

- Project import and sync preserve verbose permission rules (#4918).
- Native HTTP hooks survive project import and sync (#4921).

#### Junie

- Home sync and import support Junie's user MCP file, using its project server fields. Disabled home servers stay out of the Junie file (#4919).
- Project and user sync report the source when a skill name exceeds Junie's 64-character limit (#4926).

#### OpenCode

- Import reports the nested agent and command files it skips, with their paths (#4927).

#### Qoder

- Home sync, lint, and validate reject conditional Qoder rules before their bodies can become always-on instructions (#4930).
- Import and sync keep nested project command names and their native display labels (#4931).

#### Qwen Code

- Sync writes plan mode for subagents that request it (#4925).

#### Windsurf

- Home sync and import support the Devin CLI user MCP file and retain disabled servers (#4941).
- Devin CLI loads individual always-on rule files automatically after sync (#4940).

#### Zed

- Sync converts portable MCP timeouts to Zed seconds (#4942).
