### General

- `sync` notes each tool that lacks a hook's `event` when another tool knows it, and its summary no longer counts that hook as read there (#5301).
- With `coverage.fail-on-notes: true`, accept the `event` note under `coverage.accept` or scope the hook with `targets:`.
