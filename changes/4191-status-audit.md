### General

- `status` counts the same drift `sync --check` reports. Before, it left out `AGENTS.md`, `CLAUDE.md` and `.agnostic-ai/AGNOSTIC_AI.md`, so it could print "Drift: in sync" and `"drift_files": 0` while `sync --check` failed (#4191).
