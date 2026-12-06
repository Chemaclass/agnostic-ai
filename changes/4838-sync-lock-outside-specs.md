### General

- `sync` no longer writes its lock file into a `.agnostic-ai` linked to a folder outside the Git repository before refusing it. It now refuses that folder first, and `sync --dry-run` stops with the same message, unless `sync.allow-outside-folders` in `agnostic-ai.local.yaml` lists the folder (#4838).
