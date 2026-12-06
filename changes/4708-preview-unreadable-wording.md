### General

- `import --dry-run` words a refusal on a file you cannot read as the real import does. It now reads each file before it writes it, as the real run does, so an unreadable `.agnostic-ai/AGNOSTIC_AI.md` stops it with the real `write` message. When the run stops and undoes its writes, it now also drops the warnings it printed, as the real run does: an unreadable `.claude` no longer prints `! stat` lines before the error (#4708).
