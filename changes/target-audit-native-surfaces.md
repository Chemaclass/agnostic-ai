### By tool

#### OpenHands

- Import reads both project agent directories and respects native name precedence (#5203).
- OpenHands SDK project hooks keep native prompt and agent handlers through import and sync (#5204).
- User sync manages supported command hooks and their scripts for the local OpenHands SDK while preserving existing hook entries (#5205).

#### Claude Code

- Sync warns when agent frontmatter exceeds Claude Code's 64 KB per-file limit (#5177).
- `validate` accepts native Claude Code `Interrupt` hooks (#5178).

#### Crush

- `hook run` marks results from host substitutes for Crush's Turtle utilities as assumed (#5179).
- `hook run` includes the native event alias and a sample tool call ID for Crush `PreToolUse` hooks (#5180).

#### GitHub Copilot

- Import keeps disabled MCP servers disabled and reads wrapped and bare repository MCP files (#5173, #5181).

#### Amp

- Import and sync use the active project settings file, including an existing JSONC file (#5174).

#### Qwen Code

- Sync keeps argument filters on project command, HTTP, and prompt hooks (#5175).

#### Zed

- Import and sync keep native task arguments separate, including arguments that contain spaces, and retain extension-backed MCP settings (#5176, #5199).

#### Pi

- Import seeds project instructions from Pi’s active root override when it exists (#5190).

#### Aider

- Import reads the configured project ignore file, including paths with spaces and punctuation (#5202).

#### Ellipsis

- Import and sync preserve the optional review recheck block (#5206).

#### Kimi Code

- Import reads branded and shared project skills and skips duplicate names. Sync reports skills written below the Git root (#5186, #5194).

#### Antigravity

- Sync reuses the preferred plugin manifest and removes root duplicates it owns (#5200).

#### Gemini CLI

- Sync warns about SessionStart hooks that use the unreachable compact matcher (#5201).

#### Trae

- Import keeps module-local rule scopes and nested project command paths (#5211, #5212).

#### CodeBuddy Code

- Project hook specs keep HTTP and agent handlers and accept the UserPromptExpansion event (#5192, #5193).

#### Augment

- Import preserves project MCP servers and hooks in Auggie settings (#5208).

#### OpenCode

- Import reads JSON and JSONC project config from the root and the OpenCode directory (#5187).

#### Qoder

- Lint reports generated AGENTS.md chains above the Qoder CLI combined limit (#5195).

#### Factory

- Import preserves the hook disable flag and reads JSONC hook files with a UTF-8 byte order mark (#5182, #5183).

#### Kiro

- Workspace and named-agent MCP output keep the configured OAuth issuer (#5185).

#### Mistral Vibe

- Import reads BOM-marked UTF-16 project TOML (#5188).

#### Windsurf

- Import, validate, and sync accept Devin's native SessionTitle hook (#5189).

#### Cursor

- Import and sync preserve the native Cloud Agent environment name (#5191).

#### Continue

- Sync rejects invalid MCP connection timeouts before writing the server block (#5213).
