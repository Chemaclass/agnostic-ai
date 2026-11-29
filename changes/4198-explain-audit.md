### General

- `explain` finds a spec by a shorter name when only one spec matches: its name (`explain no-console-log`), its path without the extension (`explain rules/no-console-log`), or a skill's folder (`explain skills/greet`). Before, each answered `spec ... not found`. When several specs match, it lists them (#4198).
- `explain` errors name every form it accepts. A bare `explain` lists `--context` and `--inputs`, `--target` alone says it needs `--file` or `--context`, and a target outside `targets` lists the configured ones with the fix (#4198).
