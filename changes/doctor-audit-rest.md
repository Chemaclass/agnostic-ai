### General

- `doctor` names the first 10 missing or out of date files of each list and counts the rest, so an unsynced clone no longer pushes "Next step" off screen. `doctor -v` and `doctor --json` list them all.
- `doctor` reports a spec that no enabled target reads once, as the `LINT004` warning under "Spec health". Before, it also printed it as a failure under "Unsupported spec kinds".
- `doctor -q` prints only the sections that found something and the next step, and nothing on a healthy project. It now lists the drifted files, which it left out before.
- `doctor --json` adds `mcp_commands`, `mcp_unset_env` and `unmanaged`: the MCP server commands and whether each is on `PATH`, the unset variables a server reads, and the config files no spec generates.
- `doctor` on a build that is not a release prints the unchecked `requires` as a `!` line inside "Config". Before, the warning broke the section layout.
