### General

- `migrate --dry-run --only secrets` says which key in which file loses its literal credential value and that no copy is kept, so you can save it before you apply. `migrate` says what it removed. Both name the key and the file, never the value, and `-q` prints the line too.
- `migrate` rewrites a skill's comma-separated `allowed-tools` string, such as `allowed-tools: Read, Bash(git status:*)`, with the shared names. Before, it reported the skill as skipped on every run with no next step.
- `migrate config` fails with `unknown command "config"` and points at `--only config`. Before, it ignored the argument and applied every pending migration.
- `migrate --list` starts each line with whether the migration applies, then its ID, the group `--only` takes, its release, and its summary, in aligned columns. A migration that only renames a file says `1 to rename`.
- `migrate` and `migrate --dry-run` end a run that changes files with a count and the next command, such as `3 files in 3 migrations would change; run agnostic-ai migrate to apply`. `-q` drops that line.
- `migrate --list --dry-run` fails with `[AAI-302] --list cannot be combined with --dry-run` and its fix line.
