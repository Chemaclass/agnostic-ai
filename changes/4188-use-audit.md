### General

- `use` no longer warns that it overwrote a hand edit to `.mcp.json`, or leaves a `.mcp.json.bak`, when it imported that file in the same run and the new file holds the same servers. A file the import read in another form, and a generated file edited before the run, are still kept as `<file>.bak` and reported (#4188).
- The `now reads` table that `use` prints keeps the names in one column when a location is longer than 22 characters, and shows the folder for a kind with one file in a tool's folder, such as `.cursor/agents/` (#4188).
- `use` prints `added <tool> to targets` only after that tool's import passed. Before, a refused import printed it and then took the tool out again. The `left <tool> out of targets` note is now the last line of the error (#4188).
- `use` with several tools already in use says `to change what they read` (#4188).
- A tool added with `use --quiet` is no longer listed by a later `use` run about another tool (#4188).
- `use --help` says which files `use` changes and lists the tools it takes. `use <unknown>` lists those tools and points at `use --help`. Before, it printed the `AAI-301` fix text about `sync -t` and external adapters (#4188).
