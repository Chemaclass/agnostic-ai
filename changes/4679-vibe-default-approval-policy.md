### By tool

#### Vibe

- `approvals review` writes `default_approval_policy = "smart-approve"` to `~/.vibe/config.toml`, not `default_agent`, so a policy already set there is no longer silently kept over review. Sync leaves a different `default_approval_policy` in place with a warning and `approvals status` reports ask. A key an earlier sync wrote as `default_agent` moves over, and a hand-set `default_agent = "smart-approve"` still counts as review. Status names `--approval-policy` and `VIBE_DEFAULT_APPROVAL_POLICY` as overrides (#4679).
