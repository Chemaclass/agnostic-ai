### By tool

#### Claude Code

- `approvals status` knows that Claude Code 2.1.283 and later start in auto mode when `permissions.defaultMode` is unset: `review` no longer reports setup as missing there, and `ask` notes that Claude Code's classifier still answers until you set `permissions.default-mode: default`. A `permissions.disableAutoMode: "disable"` in `~/.claude/settings.json` is noted as keeping auto mode off (#4630).

#### Codex

- `approvals status`, the Companion and the web settings say "changed since you trusted it" when the Codex permission entry was trusted before a sync changed it, instead of saying it was never trusted (#4633).
