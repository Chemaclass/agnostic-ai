### General

- `packs new <folder>` creates a pack with a skill, an MCP server using command candidates, and a README, and `packs check <folder>` validates a pack without a project: it reports the `validate` and `lint` findings (exit 1 on an error, or on a link leaving the folder) and lists per tool what `sync` would write and what it leaves out, with the reason. `--json` prints the same data (#4399).
