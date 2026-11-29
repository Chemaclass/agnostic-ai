### General

- `project` no longer prints `project binary <path>: exit status 1` after a failed check or command. The project binary's own report is the last line, on a blocked commit too, and its exit code is passed through. An exit code above 128, which a launcher uses for a binary that a signal stopped, still gets that line.
- `project -v` shows what the sync wrote. `-q` and `-v` also reach a command given after `--`. `project --check -q` still lists the files that drifted.
- `project --check --against index` in a repository with no staged config names the Git root and says the config is not staged there. Before, it named a temporary folder that no longer existed.
- `project --help` starts with what the command is for, wraps its text, comments each example, and names `index` and `HEAD` as the values of `--against`.
