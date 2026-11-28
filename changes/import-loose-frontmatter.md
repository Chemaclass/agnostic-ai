### General

- `import claude` quotes an agent or command `description` that Claude Code accepts but YAML refuses, such as `Use when: the user asks`. It copied the line as written, and the spec then stopped `sync` and every later `import`.

### By tool

#### Cursor

- `import cursor` keeps a rule's `globs` and `description` when Cursor wrote them without quotes, such as `globs: *.ts, *.tsx`, `globs: !dist/**` or a description with `: ` in it. One such line cost the rule all of its frontmatter, so a scoped rule came back unscoped.
