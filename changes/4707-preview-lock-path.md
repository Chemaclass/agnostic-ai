### General

- `import --dry-run`, `use --dry-run` and `init --from --dry-run` stop where the real run takes the project lock: on a lock file that is a link, a folder or a pipe, or a `.agnostic-ai` folder linked where sync cannot keep its files. They print the real run's message, and print nothing before it. They used to plan a full run, or fail with `permission denied` in their temporary copy (#4707).
