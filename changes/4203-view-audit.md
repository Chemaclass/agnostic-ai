### General

- `view --scope project` outside a project, or inside the user configuration folder, now fails with AAI-003. Before, it showed the user configuration, the same as a bare `view` (#4203).
- `view --json --addr <address>` now fails on an invalid address, with the same error as without `--json`. Before, the address was not checked. A valid address still prints the overview (#4203).
- `view` and `serve` now check the port in `--addr` and `--switch-back` with the address, so a port such as 65536 fails before a server starts, and with `view --json` too. Before, it failed only when the server tried to listen (#4203).
- `view --dir <folder>` on a folder with no config now names that folder in the error, not `.`. When a folder above it holds a project, the fix line points to that project and its `--dir` value, not to `init`. For a folder in the user configuration it points to `view --scope user` (#4203).
- `view --help` now says that `agnostic-ai serve` runs the same web interface without opening a browser (#4203).
