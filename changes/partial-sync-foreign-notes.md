### General

- `sync -t <tool>` prints notes only about the tools in the run and the files it writes. Before, it could also print notes about configured tools the run left out, such as an aider note from `sync -t claude`.
- `sync` prints no note about a scoped `AGENTS.md` or a root instructions file listed in `sync.unmanaged`, since it does not write them.
