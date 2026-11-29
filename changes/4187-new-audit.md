### General

- `new rule <name> --dir <path>` no longer writes a blank line inside the rule's frontmatter. The `scope:` line is now directly followed by the closing `---` (#4187).
- `new --dry-run --quiet` prints the preview, as `init --dry-run --quiet` does. Before, it printed nothing (#4187).
