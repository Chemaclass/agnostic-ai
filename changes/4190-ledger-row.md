### General

- `sync --plan`, `sync --check` and `doctor` count a file sync no longer generates on the target that wrote it, such as `[claude]  added: 0  changed: 0  removed: 1`. Before, they listed it on an internal `[ledger]` row. A file no single target claims shows under `[no longer generated]` (#4190).
