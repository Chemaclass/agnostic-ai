### General

- `hook`, `memory`, `handoff`, `mailbox`, `conversations` and `mcp` fail on an unknown subcommand. `agnostic-ai hook memori` now prints `unknown command "memori" for "agnostic-ai hook"`, suggests `memory` and exits 1. Before, it printed the help and exited 0, so a typo in a script or a hook command passed. Each command with no argument still prints its help (#4213, #4214, #4215, #4216, #4217).
- The same six commands also fail on an unknown subcommand followed by `--help` or `-h`, such as `agnostic-ai hook memori --help`. Before, that printed the `hook` help and exited 0, so a script that probes a subcommand with `--help` passed (#4213, #4214, #4215, #4216, #4217).
