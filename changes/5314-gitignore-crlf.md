### General

- `sync` keeps Windows line endings (CRLF) in `.gitignore` and `.worktreeinclude`, so a fresh Windows checkout no longer shows them as modified (#5314).
- `sync` removes the blank line and Unix line endings earlier versions left in the managed block of a CRLF ignore file (#5314).

### By tool

#### Grok

- `sync` no longer refuses rule files that only the managed block of a CRLF `.gitignore` ignores (#5314).
