### General

- `import`, `import --dry-run` and `use` stop before writing anything when a `sources` folder leads outside the project's Git repository, so a cloned repository can no longer have import write specs into your own folders or have a preview report what they hold. The message names the folder and `sync.allow-outside-folders`, which allows it in `agnostic-ai.local.yaml`. A sibling folder in the same repository still imports (#4784).
