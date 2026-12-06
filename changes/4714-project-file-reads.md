### General

- `sync`, `lint`, `doctor` and `check` no longer wait on a pipe at `CLAUDE.md`, `.claude/settings.json`, `.gitignore`, `.npmignore`, a memory file or a hook script, and stop with an error that names the file and the 8 MiB limit when one of those files is larger, instead of reading it all into memory (#4714).
