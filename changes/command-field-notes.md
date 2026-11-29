### General

- `sync` prints a note when a command sets `model`, `argument-hint` or `allowed-tools` and a tool's command file has no such field. Before, tools such as Cursor, Gemini CLI, OpenCode, Qwen Code and Kiro got the command without the field and sync said nothing.
