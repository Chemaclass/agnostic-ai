### By tool

#### Codex

- With `memory.personal: repo`, a committed kind that never writes `.codex/config.toml`, such as `gitignore.commit: [codex:instructions]`, no longer drops the personal memory folder from `sandbox_workspace_write.writable_roots`, so Codex can still save memory there. Committing `codex:settings` or `codex:mcps` keeps the path out, as before.

#### Gemini CLI

- With `memory.personal: repo`, only a committed `settings`, `mcps` or `hooks` kind keeps the personal memory folder out of `context.includeDirectories` in `.gemini/settings.json`; committing `gemini:instructions` no longer does.

#### OpenCode

- With `memory.personal: repo`, only a committed `settings` or `mcps` kind keeps the personal memory folder out of `opencode.json`; committing `opencode:instructions` no longer drops its `external_directory` rule and memory index.

#### Qoder

- With `memory.personal: repo`, only a committed `settings`, `mcps` or `hooks` kind keeps the personal memory folder out of `permissions.additionalDirectories` in `.qoder/settings.json`; committing `qoder:instructions` no longer does.
