### General

- `sync --except` naming every target fails with `--except leaves no target to sync` and writes nothing, at project and user scope. Before, it synced every target (#4190).
- `sync` warns about a hook `validate` rejects, such as an unknown event or a missing `event:`, naming the spec. The warning prints on stderr under `--quiet`. The first-sync list of what each tool reads, and `use`, leave out a hook with no event, which reaches no file (#4190).
- `sync --dry-run` prints files in the same order on every run, whatever `--jobs` is. Before, files of different targets interleaved differently each time (#4190).
- `sync --scope user --check` lists one drifted file per line, with the home folder shown as `~`, grouped as missing, out of date, edited since the last user-level sync, and no longer generated. It prints `to reconcile, run: agnostic-ai sync --scope user` on stderr, and the error reads `user configuration drift: <n> files`. The ownership state file is no longer listed as drift. Before, every absolute path, the state file included, was joined on one error line (#4190).
- `sync --scope user --check --format github` prints one `::error file=...` annotation per drifted file. Before, it printed the plain report (#4190).
- `sync --scope user` counts what it changed: `Synced user configuration to 2 targets. 4 created.`, then `All files up to date.` on a run that changed nothing. `-v` lists each changed file. With no user specs it prints the `no user specs found` hint on stderr (#4190).
- `sync` rejects flags that did nothing, with an `[AAI-302]` error, as `--scope user` already did: `--format github` without `--check`, `--watch-poll` without `--watch` (also with `--check`), `--plan` with `--dry-run`, and `--watch` with `--plan`, which planned once and never watched (#4190).
- A bad `sync --format`, `--gitignore`, or `--against` value prints the `[AAI-302]` code and a `fix:` line, as a bad `--jobs` value does. The message text is unchanged (#4190).
- `sync --help` shows `--backup` with no value placeholder. Before, it read `--backup agnostic-ai revert`, as if the flag took a value (#4190).
