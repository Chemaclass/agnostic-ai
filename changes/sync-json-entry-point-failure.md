### General

- `sync --json` keeps the files of the last sync when one entry point fails to write, such as `GEMINI.md` with a folder in its place. It reports the failure and the entry points it wrote or left unchanged before it. Before, it deleted those entry points and `AGNOSTIC_AI.md` as stale files, and dropped them from the ledger.
- `sync --json -t <tool>` with no configured targets keeps a failed tool's earlier files, such as Amp's `.agents/setup`. Before, it deleted them as stale files.
- `sync --json` reports a failed update of `.agnostic-ai/outputs.lock` and keeps the previous file and its ledger entry. Before, it reported the error and then deleted the file as stale.
- `sync` replaces `.agnostic-ai/outputs.lock` whole, so a write that fails partway, as on a full disk, leaves the previous file. A linked `outputs.lock` stays a link. Before, a failed write could leave the file short or empty.
