### General

- `sync` leaves a hook out of `.cursor/hooks.json` when Cursor has no event of that name, such as Claude Code's `PreToolUse`, and prints a note. With `on-unsupported: error` it stops. Before, it wrote the event there, where Cursor ignores it (#4215).
- `lint` warns with LINT070 when a hook reaches Cursor on an event `.cursor/hooks.json` does not take while another target has it. The finding says Cursor still runs the Claude Code copy when Claude Code gets the hook (#4215).
- `hook run --expect` fails when sync leaves the hook out of `.cursor/hooks.json`. Its note says sync left the hook out, and when Cursor runs the Claude Code copy instead (#4215).
