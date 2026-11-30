### General

- `--quiet` silences warnings for its own command only. Before, a command run in the same process after a quiet one, such as a sync the web interface starts, printed none of its warnings. Within a quiet command, warnings also stay silenced after a step that renders a target for its own report, such as `explain`, `why`, `graph` or `compare`.
