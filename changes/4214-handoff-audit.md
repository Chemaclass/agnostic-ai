### General

- `handoff list` rows fit a terminal. The commit shows its first 12 characters. The worktree and the note file print relative to the project root, or from the home folder as `~/`. Before, a row held the full commit ID and two absolute paths (#4214).
- `handoff list` names a detached task `detached-` plus the first 12 characters of its commit. Before, the name held the full commit ID (#4214). The note file name in the table is shortened the same way, and `--json` has the full name.
- `handoff list` fails with Git's error and the project path when Git cannot say which note files it tracks. Before, a failed lookup could not be told from an empty list (#4214).
- `handoff list --json` prints the rows as a JSON array with the full commit and absolute paths, and `[]` when there is no handoff (#4214).
- `handoff list --help` says which note files it reads, which notes it skips, and what `removed`, `unknown` and `-` mean in a row (#4214).
- `handoff list` is faster with many notes. It asks Git about all note files of a project at once, where it started two Git processes per file (#4214).
