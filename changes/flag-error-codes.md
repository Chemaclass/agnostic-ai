### General

- Every flag misuse now carries the `[AAI-302]` code and a `fix:` line, so `agnostic-ai explain AAI-302` applies and scripts can key on the code. Before, about forty of them printed a bare line, among them `-q -v` together, a `--scope` value a command does not take, the flag checks of `hook run`, `hook paths`, `explain --file`, `verify --record`, `memory import`, `serve`, `graph`, `approvals log`, `mailbox stats`, `mailbox`, `new --dir`, `new --scope user`, `project` and `migrate --only`.
- `hook run`, `why` and `graph` word a bad `--format` value the way `sync --check` does: `--format: expected "text" or "json", got "x"`.
