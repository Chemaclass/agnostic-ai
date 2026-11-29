### General

- `view --scope project` outside a project, or inside the user configuration folder, now fails with AAI-003. Before, it showed the user configuration, the same as a bare `view` (#4203).
- `view --json --addr <address>` now fails on an invalid address, with the same error as without `--json`. Before, the address was not checked. A valid address still prints the overview (#4203).
- `view --dir <folder>` on a folder with no config now names that folder in the error, not `.`. When a folder above it holds a project, the fix line points to that project and its `--dir` value, not to `init` (#4203).
- `view --help` now says that `agnostic-ai serve` runs the same web interface without opening a browser (#4203).
