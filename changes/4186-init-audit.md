### General

- `init [dir]` refuses an absolute path, a path that leaves the project, and the name of a config file (`agnostic-ai.yaml`, `agnostic-ai.local.yaml`), and writes nothing. Before, `init /abs/dir` wrote `sources:` paths that pointed at folders it had not created (#4186).
- `init` refuses to scaffold through a symlink that leads outside the project, such as a linked `[dir]`, a linked source folder with `--demo` or `--preset`, or a linked memory folder with `--memory`. Before, it wrote the folders and files there (#4186).
- `init "team #1"` writes `sources:` paths that name the folders it created. Before, the config read each path as `team`, since YAML took the rest as a comment (#4186).
- `init` with an unknown name in the piped target list leaves no `.gitignore` or `.agnostic-ai/` behind (#4186).
- `init --from <unknown>` fails before it writes anything. Before, it created the project first, so the corrected run stopped with `agnostic-ai.yaml already exists` (#4186).
- `init --from <tool>` prints one next steps block, the import's. Before, the first block suggested the import that was about to run (#4186).
- A piped target list accepts names in any case, such as `Claude,CODEX`, for `init` and the first-sync picker. A near miss gets `did you mean claude?`, and the list of valid names is sorted (#4186).
- `init --help` says the default layout creates each source folder on first use, and its `--gitignore` line names the default once (#4186).
- A second `init` says the folder is already a project and names `agnostic-ai use <tool>` and `agnostic-ai sync` (#4186).
- `init --memory` prints an `enabled shared memory` line, which names `agnostic-ai.local.yaml` when it set repo mode there (#4186).
