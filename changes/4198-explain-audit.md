### General

- `explain` finds a spec by a shorter name when only one spec matches: its name (`explain no-console-log`), its path without the extension (`explain rules/no-console-log`), or a skill's folder (`explain skills/greet`). Before, each answered `spec ... not found`. When several specs match, it lists them (#4198).
