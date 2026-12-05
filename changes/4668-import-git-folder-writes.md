### General

- `import` refuses to write into a `.git` folder when a spec folder is a link there, such as `.agnostic-ai/rules` linked to `.git` or `.git/hooks`, as `sync` and the link read checks refuse such a link. It used to write the imported specs into `.git`. `import --dry-run` stops with the same message, and `use --dry-run` fails as `use` does (#4668).
