### General

- `explain` finds a spec by a shorter name when only one spec matches: its name (`explain no-console-log`), its path without the extension (`explain rules/no-console-log`), or a skill's folder (`explain skills/greet`). Before, each answered `spec ... not found`. When several specs match, it lists them. `--layers` and `--scope user` take the same short names (#4198).
- `explain` errors name every form it accepts. A bare `explain` lists `--context` and `--inputs`, `--target` alone says it needs `--file` or `--context`, and a target outside `targets` lists the configured ones with the fix (#4198).
- `explain <spec>` lists the configured targets and sums up the rest in one line, such as `would also emit for 28 targets not enabled; pass -v to list them`. Before, about 30 rows for tools the project does not use followed the answer. `-v` shows them, `-q` drops the line, and `--json` is unchanged (#4198).
- `explain --file` says when the file is not on disk (`note: src/missing.js does not exist; matching is by path only`, `file_note` in JSON) and refuses a directory. Before, it reported both as if they were files (#4198).
