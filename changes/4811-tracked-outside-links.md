### General

- `import` and `use` now stop on a tool folder the repository commits as a link that leads outside the Git repository, such as `.claude` linked to `~/.claude`, or a folder an `outputs.<tool>` setting names, such as `skills-dir`, reached through such a link, unless `sync.allow-outside-folders` in `agnostic-ai.local.yaml` lists the folder. A link you made and never committed still imports (#4811).
