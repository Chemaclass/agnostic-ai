### General

- `sync --dry-run` now quotes each line of a file preview that holds a control character, such as a pack's rule or skill name with an escape code. Plain lines print as before, and the files `sync` writes do not change (#4659).
- The hint to set `targets` by hand, shown when `use` cannot rewrite the list, quotes a target name that holds a control character.
