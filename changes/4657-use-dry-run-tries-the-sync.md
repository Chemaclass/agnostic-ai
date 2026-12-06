### General

- `use --dry-run` ends as `use` does on a generated file or folder you cannot read or write, and on a link the sync refuses to write through: the preview runs the real sync in its copy of the project, which holds the project's modes, and plans the writes it leaves alone outside the project (#4657).
- `use --dry-run` no longer fills the built-ins cache in your cache folder; it reads the cache when it is complete and otherwise builds the built-ins in a temporary folder it removes (#4751).
