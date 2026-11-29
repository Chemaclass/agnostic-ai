### General

- `lsp` underlines a whole line for each lint finding: the line of the key the finding is about when the check knows it, and the first line otherwise. A hook with no `command` (LINT052) is marked on its `command:` key, or on the key written in its place, such as `run:`. Before, every finding covered only the first character of the file (#4218).
- `lsp` with an argument, such as `agnostic-ai lsp bogus`, fails with `unknown command "bogus" for "agnostic-ai lsp"` and exit code 1. Before, it ignored the argument and started the server, which waited on standard input with no message (#4218).
- `lsp --stdio` starts the server. Language clients often add that flag to pick the stdio transport, the only one the server has. Before, it failed with `unknown flag: --stdio` (#4218).
- `lsp` reports the CLI version as `serverInfo.version` in its `initialize` response, so an editor log shows which binary answers. Before, the version was the fixed text `lsp` (#4218).
- `lsp` finds the project when the editor opens a folder inside it, or names no root. It reads the root from `rootUri`, then the first `workspaceFolders` entry, then `rootPath`, then the working directory, and lints the nearest folder at or above it that has a config. Before, it read `rootUri` only and reported `no agnostic-ai.yaml` for any folder below the project root (#4218).
