### General

- `revert -t <name>` with a name no adapter matches now fails with AAI-301 and exit code 1, and reverts nothing. Before, it printed the error, reverted the entry-point files, and exited 0. `revert --json` exits 1 whenever its `errors` list is not empty.
- `revert` rejects a stray argument: `revert extra` fails and changes nothing, and `revert claude` points to `revert --only claude`. Before, the argument was ignored and the full revert ran.
- `revert` lists a restored backup of an output that sync removed under `← revert removed outputs`. Before, it was counted under `entry-points`.
- `revert` ends with one line for the run, such as `reverted: 1 restored, 2 removed, 0 kept`, or `nothing to revert`. Under `--dry-run` the line ends in `(dry-run)`. A target with nothing to report no longer prints a bare `← revert <target>` header.
- `revert --force` removes the folders it emptied, such as `.claude/skills/<name>/`. Before, they stayed behind as empty folders.
- `revert --dry-run --json` adds `"dry_run": true`, so a consumer can tell a preview from a real revert. The field is absent without `--dry-run`.
