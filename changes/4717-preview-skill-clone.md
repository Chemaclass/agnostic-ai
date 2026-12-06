### General

- `import --dry-run` and `use --dry-run` plan a skill or rules folder that is its own Git clone, or holds one, as the real import copies it without its history. The preview used to leave it out, as it leaves out other nested repositories in tool folders, such as worktrees (#4717).
