### By tool

#### Ellipsis

- **Breaking:** `sync` writes the reviewer, `combine` and `recheck` with `harness: {type, model}` and a top-level `prompt`, the shape the Ellipsis schema now documents (#5356). `type` is `claude_code`, `codex`, or `antigravity`. A spec that still sets a `claude_code`, `codex`, or `gemini` block writes no file, keeps the deployed one, and prints a note naming the new shape; `gemini` becomes `antigravity`. `combine` and `recheck` now need a `harness`. `import ellipsis` reads the new shape and stops on the old one.
