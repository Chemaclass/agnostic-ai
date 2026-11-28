### By tool

#### Cursor

- `import cursor` keeps a rule's `globs` and `description` when Cursor wrote them without quotes, such as `globs: *.ts, *.tsx`, `globs: !dist/**` or a description with `: ` in it. One such line cost the rule all of its frontmatter, so a scoped rule came back unscoped.
