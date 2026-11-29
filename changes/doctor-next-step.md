### General

- `doctor` names every check that found something under "Next step": a missing MCP server command, an unset `${NAME}` a server reads, and what `--check-globs` and `--check-references` report. Before, it printed "All checks passed. Nothing to do." after those ✗ lines.
