### General

- `sync` no longer notes `$N` written right after one or two capital letters, such as `ID$1`, as an argument placeholder. Claude Code keeps it as literal text, so the note was false and `on-unsupported: error` failed on it (#5363).
