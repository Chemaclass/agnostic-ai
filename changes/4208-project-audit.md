### General

- `project` no longer prints `project binary <path>: exit status 1` after a failed check or command. The project binary's own report is the last line, on a blocked commit too, and its exit code is passed through.
- `project extra` now fails at once and says to put the command after `--`. Before, it started the project binary, which answered `unknown command "extra" for "agnostic-ai"`.
- `project -v` shows what the sync wrote. `-q` and `-v` also reach a command given after `--`.
- `project --check --against index` in a repository with no staged config names the Git root and says the config is not staged there. Before, it named a temporary folder that no longer existed.
- `project --help` starts with what the command is for, wraps its text, comments each example, and names `index` and `HEAD` as the values of `--against`.
