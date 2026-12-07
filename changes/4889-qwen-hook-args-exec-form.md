### By tool

#### Qwen Code

- `sync` writes a hook's `args` as the handler's `args` list (exec form, Qwen Code 0.29.2), so `${QWEN_PROJECT_DIR}` in an argument expands and no shell quoting applies. Hooks without `args` and decision-wrapped hooks are unchanged (#4889).
