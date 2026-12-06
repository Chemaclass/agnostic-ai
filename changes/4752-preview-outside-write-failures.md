### General

- `use --dry-run` now fails, with the real run's message, where the real run cannot write outside the project: a read-only `.git/info/exclude` or `.git/info` folder, or a memory home it cannot create the project's store in. It still creates, changes and leaves nothing (#4752).
