### General

- `import` and `import --dry-run` now stop on a file link in a folder an `outputs.<tool>` setting names, such as `outputs.antigravity.agents-dir` or `outputs.codebuddy.commands-dir`, and on a file an `outputs.<tool>` file setting names, such as `outputs.ellipsis.review-file`, that is itself a link, when it leads outside the project, into a Git folder, or to a file Git ignores, as they already did in a tool's own folder. Before, the import copied such a file into `.agnostic-ai/` (#4831).
