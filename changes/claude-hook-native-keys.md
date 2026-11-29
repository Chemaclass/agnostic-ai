### By tool

#### Claude Code

- A hook spec that sets `if`, `once`, `async`, `asyncRewake` or `shell` under `x-claude` now gets them in project and user settings, and `hook run` reads them. Before, sync dropped them without a note.
- A hook with `decision: stdout` always runs in the foreground, so its decision can block the tool call.
