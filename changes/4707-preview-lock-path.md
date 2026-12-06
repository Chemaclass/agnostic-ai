### General

- `import --dry-run`, `use --dry-run` and `init --from --dry-run` refuse a project lock file they would write through a link, or a `.agnostic-ai` folder linked where sync cannot keep its files, with the message the real run prints. They used to plan a full run, or fail with `permission denied` in their temporary copy (#4707).
