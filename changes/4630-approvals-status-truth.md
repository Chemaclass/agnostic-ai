### By tool

#### Claude Code

- `approvals status` knows that Claude Code 2.1.283 and later start in auto mode when `permissions.defaultMode` is unset: `review` no longer reports setup as missing there, and `ask` notes that Claude Code's classifier still answers until you set `permissions.default-mode: default`. A `permissions.disableAutoMode: "disable"` in `~/.claude/settings.json` makes Claude Code fall back to ask, with that key as the reason. The same holds for every tool whose file holds a value that keeps its reviewer from running, such as Codex `approval_policy = "never"`, so status no longer reports review in effect beside a note that says the reviewer cannot run (#4630).

#### Codex

- `approvals status`, the Companion and the web settings say "changed since you trusted it" when the Codex permission entry was trusted before a sync changed it, instead of saying it was never trusted (#4633).
