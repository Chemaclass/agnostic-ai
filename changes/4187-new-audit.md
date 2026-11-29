### General

- `new rule <name> --dir <path>` no longer writes a blank line inside the rule's frontmatter. The `scope:` line is now directly followed by the closing `---` (#4187).
- `new --dry-run --quiet` prints the preview, as `init --dry-run --quiet` does. Before, it printed nothing (#4187).
- `new` names `--dir` when its value is refused, such as `--dir "../x": parent traversal is not allowed`. Before, the error said "invalid scope" (#4187).
- `new` reports an unknown kind before it checks `--dir` or `--scope`. Before, `new bogus x --dir src` said `--dir is supported only for rules` (#4187).
