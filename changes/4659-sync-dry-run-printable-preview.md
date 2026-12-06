### General

- `sync --dry-run` now quotes each line of a file preview, and each changed line of `--diff`, that holds a character a terminal acts on, such as an escape code from a pack's rule or skill name. Other lines print as before, a no-break space or an emoji included, and the files `sync` writes do not change (#4659).
- `render` quotes such a line the same way.
- The hint to set `targets` by hand, shown when `use` cannot rewrite the list, quotes a target name that holds a control character.
