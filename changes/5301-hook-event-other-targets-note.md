### General

- Project `sync` notes each tool that lacks a hook's `event` when another tool knows it, and the summary no longer lists that hook for that tool (#5301).
- With `coverage.fail-on-notes: true`, accept the note (`kind: hooks`, `field: event`) under `coverage.accept`, or scope the hook with `targets:`.
