### By tool

#### Codex

- In a linked Git worktree, `doctor` and `sync` check Codex hook trust against the main checkout's `.codex/hooks.json`, the file Codex runs there, so trusted hooks no longer show as untrusted. When the main checkout has no hooks file, they say to run `sync` there (#5344).
