### By tool

#### Kiro

- `hook run` reads a Kiro `UserPromptSubmit` hook that exits 2, or exits 0 with `{"decision":"block"}` (top level or under `hookSpecificOutput`), as `block`, with a note that this needs Kiro CLI 3.7 or later. Other non-zero exits stay `allow` and no longer claim the output goes to context. On `Stop`, the nested `hookSpecificOutput.decision` shape now reads as a block, and exit 2 reads as `allow` since Kiro treats it as informational there. The hook docs say the same (#4682).
