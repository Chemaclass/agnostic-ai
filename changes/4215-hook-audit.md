### General

- `hook run` warns when a hook's `event:` is not a Cursor event but sync still writes it to `.cursor/hooks.json`. Before, it printed only `cursor: not run (cursor has no PreToolUse event)`. The exit code is unchanged.
- `hook guard after-edit` finds the edited spec when the hook starts in a folder below the project root and the payload names a relative path without a `cwd`. Before, it read the path from the project root, found no spec, and stayed silent.
