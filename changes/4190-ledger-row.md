### General

- `sync --plan`, `sync --check` and `doctor` count a file sync no longer generates on the target that wrote it, such as `[claude]  added: 0  changed: 0  removed: 1`. Before, they listed it on an internal `[ledger]` row. A file several targets wrote, a file of a target you removed, and a file from a sync before this release show under `[no longer generated]`. Sync now records which target wrote each file, so one sync on this release names the writers (#4190).
