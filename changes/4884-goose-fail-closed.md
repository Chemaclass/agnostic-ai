### By tool

#### Goose

- `sync` writes `on_failure: block` for a `PreToolUse` hook with `failClosed: true`, so a failed guard hook denies the tool call. On other events sync prints a note (#4884).
