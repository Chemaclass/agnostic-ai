### General

- `sync --json` keeps the files of the last sync when one entry point fails to write, such as `GEMINI.md` with a folder in its place. It reports the failure and the entry points it wrote or left unchanged before it. Before, it deleted those entry points and `AGNOSTIC_AI.md` as stale files, and dropped them from the ledger.
- `sync --json -t <tool>` with no configured targets keeps a failed tool's earlier files, such as Amp's `.agents/setup`. Before, it deleted them as stale files.
