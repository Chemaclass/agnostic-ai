### General

- `hook run` adds a note when a hook's `event:` is not a Cursor event but sync still writes it to `.cursor/hooks.json`. Before, it printed only `cursor: not run (cursor has no PreToolUse event)`. The exit code is unchanged.
- `hook guard after-edit` finds the edited spec when the hook starts in a folder below the project root and the payload names a relative path without a `cwd`. Before, it read the path from the project root, found no spec, and stayed silent.
- `hook guard` with a name other than `after-edit` or `stop` fails with `unknown guard` and exit code 1 outside a project too. Before, it exited 0 there with no output, and failed only inside a project.
- `hook paths` and `hook worktree-remove` report a bad payload in plain words, such as `read claude hook payload: not a JSON object` and `parse worktree removal payload: no payload on stdin`. Before, they printed the decoder's text, with Go type names. The exit code is unchanged.
- `hook run --help` lists the tools it builds payloads for in order, with commas. Before, it joined the 17 names with "and".
- `hook run` errors are clearer. A hook name it cannot find lists the hooks that exist. A `--payload` file it cannot read is named once. A `--target` name that is no tool says `unknown target`. A missing `--edit` or `--bash`, and the two together, no longer carry a `claude:` prefix.
