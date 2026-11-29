### General

- `approvals log` lines up the call and the detail on every row. Before, a decision with a rule, such as `asked (outside-project)`, pushed them to the right.
- `approvals log --since` says `No approvals decisions in the last 1h (2 older).` when the log holds only older decisions. Before, it said that no decision was logged.
- `approvals log --since` refuses a negative duration. Before, it printed the whole log. The help names the units: `s`, `m` or `h`.
- `approvals status` no longer prints the Qwen Code auto mode note on a machine with no Qwen Code settings folder. The note still shows once that folder exists.
- `approvals ask --quiet` no longer prints its confirmation line. It still says when a native reviewer stays on.
