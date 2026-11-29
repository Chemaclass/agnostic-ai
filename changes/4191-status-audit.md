### General

- `status` counts the same drift `sync --check` reports. Before, it left out `AGENTS.md`, `CLAUDE.md` and `.agnostic-ai/AGNOSTIC_AI.md`, so it could print "Drift: in sync" and `"drift_files": 0` while `sync --check` failed (#4191).
- `status` starts every value in the same column, and prints the empty `targets` warning after the block. Before, "Last sync:" pushed its value two columns right and the warning sat in the middle. Scripts that match the text output, such as `Drift:   in sync`, need the new spacing or `--json` (#4191).
