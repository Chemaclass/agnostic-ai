### General

- `view --scope project` outside a project now fails with AAI-003. Before, it showed the user configuration, the same as a bare `view` (#4203).
- `view --json --addr <address>` now fails with AAI-302, because `--json` starts no server. Before, the address was ignored without a check (#4203).
