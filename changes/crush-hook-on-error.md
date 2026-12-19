### By tool

#### Crush

- `sync` writes `x-crush.on_error` (`allow` or `deny`) on a `PreToolUse` hook, so a guard can fail closed, and `import` keeps it. Another event or value gets a note and is left out (#5360).
