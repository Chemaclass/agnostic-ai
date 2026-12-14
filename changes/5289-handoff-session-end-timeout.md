### General

- The `handoff-hook` built-in gives its `SessionEnd` hook a time limit of 3 seconds on Codex, the documented maximum, and 10 seconds on Claude Code, so the snapshot of a large repository is no longer cut off at the default 1 and 1.5 seconds (#5289).
