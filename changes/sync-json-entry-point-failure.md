### General

- `sync --json` keeps the files of the last sync when one entry point fails to write, such as `GEMINI.md` with a folder in its place. It reports the failure and the entry points it wrote or left unchanged before it. Before, it deleted those entry points and `AGNOSTIC_AI.md` as stale files, and dropped them from the ledger.
- `sync --json -t <tool>` with no configured targets keeps a failed tool's earlier files, such as Amp's `.agents/setup`. Before, it deleted them as stale files.
- `sync --json` no longer deletes `.agnostic-ai/outputs.lock` as a stale file after failing to update it, and keeps its ledger entry. Before, it reported the error and then deleted the file.
- `sync --untrack` on a run that leaves out a target, such as `--only` or a run where a target fails, takes out of the Git index only the files that run wrote. Before, it also took out files under paths it kept from the last sync, which a folder of your own files may now hold.
