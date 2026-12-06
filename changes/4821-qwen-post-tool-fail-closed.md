### By tool

#### Qwen Code

- `failClosed: true` on a hook now writes `"onFailure": "block"` on `PostToolUse` and on the native events `PostToolBatch`, `UserPromptExpansion`, `PreCompact` and `TodoCreated`, as Qwen Code 0.29.4 evaluates it there. Sync no longer reports the key as ignored on those events (#4821).
