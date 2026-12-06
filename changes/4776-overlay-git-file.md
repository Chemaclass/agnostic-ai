### General

- `use` and `sync` restore an overlay folder that holds a `.git` file, as Git leaves in a submodule or a linked worktree: they leave that file out and restore the rest, as `use --dry-run` already planned. Before, the real run stopped with a refusal to read it (#4776).
