### General

- `use` in a project with no `agnostic-ai.yaml` refuses an `agnostic-ai.local.yaml` that is not valid YAML before it writes the project, and takes back the lock file and `.gitignore` lines it added, as `use --dry-run` writes nothing (#4854).
