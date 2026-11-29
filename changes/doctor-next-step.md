### General

- `doctor` names every check that found something under "Next step": a missing MCP server command, an unset `${NAME}` a server reads, a Claude skill override, and what `--check-globs` and `--check-references` report. Before, it printed "All checks passed. Nothing to do." after those lines.
- `doctor -t <tool>` checks the commands of the MCP servers that tool starts, not of every server.
