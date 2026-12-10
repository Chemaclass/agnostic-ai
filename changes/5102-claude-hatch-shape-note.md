### By tool

#### Claude Code

- Project sync now prints a note when an `x-claude` settings value of a different shape replaces the translated value. Before, a value such as `x-claude.permissions: "oops"` removed the spec's `permissions.deny` rules from `.claude/settings.json` and sync said nothing (#5102).
