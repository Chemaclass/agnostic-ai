### By tool

#### Claude Code

- When `approvals.mode` or `approvals.tools.claude` is `ask` in your home config, `sync --scope user` writes `permissions.defaultMode: "default"`, so Claude Code 2.1.283 and later show prompts instead of starting in auto mode. Removing the setting removes it, and `review` replaces it with `auto`; a value you set yourself stays, and a config with no `approvals` block writes nothing (#4631).

#### Qwen Code

- An explicit `ask` in `approvals` writes `tools.approvalMode: "default"` with `sync --scope user`, so trusted folders stop starting in auto mode (#4631).
