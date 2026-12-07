### By tool

#### Qwen Code

- `sync` writes a hook's `args` as the handler's `args` list (exec form, Qwen Code 0.29.2), so `${QWEN_PROJECT_DIR}` in an argument expands and no shell quoting applies. Project and user-level files write the same handler, and both note that Qwen ignores `shell` with `args`. Hooks without `args` and decision-wrapped hooks are unchanged (#4889).
- `sync` no longer notes, or refuses under `on-unsupported: error`, a `${CLAUDE_PROJECT_DIR}` in an exec-form Qwen hook: Qwen Code replaces it in `command` and `args` (#4889).
- `sync` notes a Qwen hook with `args` whose `command` holds a space, since exec form runs it as one program name (#4889).
