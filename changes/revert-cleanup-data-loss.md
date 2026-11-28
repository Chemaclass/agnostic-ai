### General

- `revert --force` no longer deletes a shared skill it just restored. With `sync.shared-skills`, two output paths name one file through a linked folder, and the second pass removed what the first put back, along with its only backup.
- `cleanup` leaves a `.bak` under the source folder alone, such as `.agnostic-ai/AGNOSTIC_AI.md.bak`. Sync writes no backup there, so the file is yours.
- `cleanup` waits for a running `sync` or `revert` to finish before it deletes backups. `cleanup --dry-run` still runs at once.
- `doctor --fix` waits for a running `sync` or `revert` to finish before it rewrites files. A plain `doctor` still runs at once.
