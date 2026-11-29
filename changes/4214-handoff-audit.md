### General

- `handoff list` rows fit a terminal. The commit shows its first 12 characters. The worktree and the note file print relative to the project root, or from the home folder as `~/`. Before, a row held the full commit ID and two absolute paths (#4214).
- `handoff list --json` prints the rows as a JSON array with the full commit and absolute paths, and `[]` when there is no handoff (#4214).
- `handoff list --help` says which note files it reads, which notes it skips, and what `removed`, `unknown` and `-` mean in a row (#4214).
- `handoff list` is faster with many notes. It asks Git about all note files of a project at once, where it started two Git processes per file (#4214).
