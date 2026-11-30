### General

- `sync` leaves a hook out of `.cursor/hooks.json` when Cursor has no event of that name, such as Claude Code's `PreToolUse`, and prints a note. With `on-unsupported: error` it stops. `sync --scope user` does the same for `~/.cursor/hooks.json`, keeps your own entries, and removes the one an earlier sync wrote. Before, both wrote the event there, where Cursor ignores it (#4215).
- `lint` warns with LINT070 when a hook reaches Cursor on an event `.cursor/hooks.json` does not take while another target has it. The finding says Cursor still runs the Claude Code copy when Claude Code gets the hook (#4215).
- `hook run --expect` fails when sync leaves the hook out of `.cursor/hooks.json` and Claude Code does not get it, so Cursor runs it in no form. When Claude Code gets it, Cursor runs that copy and `--expect` is unchanged. The Cursor line notes both cases (#4215).
