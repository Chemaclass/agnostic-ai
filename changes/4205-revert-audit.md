### General

- `revert -t <name>` with a name no adapter matches now fails with AAI-301 and exit code 1, and reverts nothing. Before, it printed the error, reverted the entry-point files, and exited 0. `revert --json` exits 1 whenever its `errors` list is not empty.
