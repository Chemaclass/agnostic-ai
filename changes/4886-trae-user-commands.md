### General

- `sync --scope user` and the other user-level commands now read `$AGNOSTIC_AI_HOME/commands/`, so a file already there is parsed as a command spec. Targets without user-level commands warn and skip it. `new command --scope user` creates one there (#4886).

### By tool

#### Trae

- `sync --scope user` writes each home command spec to `~/.trae/commands/<name>.md` with `name` and `description` frontmatter. It removes only files it wrote and stops on a hand-written file with the same name. It notes dropped fields and Claude Code syntax, and `on-unsupported: error` fails on the syntax, as project sync does (#4886).
