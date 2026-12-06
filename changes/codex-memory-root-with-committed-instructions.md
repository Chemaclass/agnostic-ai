### General

- In a linked worktree, the Windsurf target (Devin CLI config) keeps the main checkout's handoff folder in `permissions.allow` when the committed Windsurf kinds leave out `settings`, as its personal memory rule already did.

### By tool

#### Codex

- With `memory.personal: repo`, a committed kind that never writes `.codex/config.toml`, such as `gitignore.commit: [codex:instructions]`, no longer drops the personal memory folder from `sandbox_workspace_write.writable_roots`, so Codex can still save memory there. The same holds for the main checkout's handoff folder that a linked worktree grants. Committing `codex:settings` or `codex:mcps` keeps both paths out, as before.

#### Gemini CLI

- With `memory.personal: repo`, only a committed `settings`, `mcps` or `hooks` kind keeps the personal memory folder out of `context.includeDirectories` in `.gemini/settings.json`; committing `gemini:instructions` no longer does.

#### OpenCode

- With `memory.personal: repo`, only a committed `settings`, `mcps` or `agents` kind keeps the personal memory folder out of `opencode.json` and its agent files; committing `opencode:instructions` no longer drops its `external_directory` rules for that folder and for the handoff folder of a linked worktree, or its memory index.

#### Qoder

- With `memory.personal: repo`, only a committed `settings`, `mcps` or `hooks` kind keeps the personal memory folder out of `permissions.additionalDirectories` in `.qoder/settings.json`; committing `qoder:instructions` no longer does, for the handoff folder of a linked worktree too.
