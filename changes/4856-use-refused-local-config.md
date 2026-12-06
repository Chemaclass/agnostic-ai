### General

- `use` in a project with no `agnostic-ai.yaml` checks `agnostic-ai.local.yaml` the way the config load does before it writes anything, so a personal config the load refuses (for example `sync: 5`, or one that lists the tool's instructions file in `sync.unmanaged`) stops it with nothing written and the words of `use --dry-run` (#4856).
