### General

- `hook run` warns when a hook's `event:` is not a Cursor event but sync still writes it to `.cursor/hooks.json`. Before, it printed only `cursor: not run (cursor has no PreToolUse event)`. The exit code is unchanged.
