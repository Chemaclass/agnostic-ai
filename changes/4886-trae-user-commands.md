### General

- `sync --scope user` and the other user-level commands now read `$AGNOSTIC_AI_HOME/commands/`, so a file already there is parsed as a command spec. Targets without user-level commands warn and skip it. `new command --scope user` creates one there (#4886).

### By tool

#### Trae

- `sync --scope user` writes each home command spec to `~/.trae/commands/<name>.md` with `name` and `description` frontmatter. It stops on a hand-written file with the same name and other content, takes over one with matching content, and removes only files it owns. A path another tool already owns stops sync. It notes dropped fields and Claude Code syntax, and `on-unsupported: error` fails on the syntax, as project sync does (#4886).
