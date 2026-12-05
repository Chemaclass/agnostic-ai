### By tool

#### Codex

- A hook with `failClosed: true` now writes `"onFailure": "block"` (Codex 0.173.0), so a failed command or MCP-tool hook blocks the action. Sync leaves it out of an `async` hook and prints a note. `import codex` reads `onFailure: "block"` back as `failClosed: true` (#4671).

#### Qwen Code

- A hook with `failClosed: true` now writes `"onFailure": "block"` on command and HTTP handlers (Qwen Code 0.29.4). Sync leaves it out and prints a note on events other than `PreToolUse`, `UserPromptSubmit` and `PermissionRequest` (#4671).

#### Grok

- A hook with `failClosed: true` now writes `"failClosed": true` (Grok Build 1.0.71). Sync leaves it out and prints a note on events other than `PreToolUse` and `UserPromptSubmit` (#4671).
