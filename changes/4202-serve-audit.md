### General

- `serve` exits 1 with the `AAI-003` error when the folder has no project config, also from a subfolder of a project. Before, it started and answered every page with HTTP 500.
- `serve` says `<address> is already in use` when the port is taken, names the agnostic-ai server that holds it, and points to `--addr` and `view`. Before, it printed Go's `listen tcp ... bind` text.
- `serve --dir` and `mcp tools --dir` say `--dir <path>: no such directory` or `--dir <path>: not a directory`. Before, they printed a chdir error with the path twice.
- `serve --help` starts with "Serve", since only `--open` opens a browser, and points to `view` for opening or reusing a server.
- `serve -q` prints only the address line. Before, it printed the whole startup banner.
