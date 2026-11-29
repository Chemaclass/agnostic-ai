### General

- `compare` no longer calls a `model` or `effort` map "unsupported" on a target the map leaves out. A spec with `model: {claude: opus}` now shows `excluded` with "the spec sets no model for cursor", and the row does not count as a difference.
- `compare` no longer calls a field "unsupported" when the target writes the same files without it and the adapter reports no loss. A rule's `alwaysApply: true` on a tool that loads the rule anyway now shows `unknown` with "the output is the same without this field".
- `compare` no longer counts the `type` row of an MCP server as a difference when the spec sets no `type` and one tool writes no transport key. A command-only server that both tools launch the same way now reports 0 differing fields.
- `compare --help` lists the five results as the report prints them (`preserved`, `translated`, `unsupported`, `excluded`, `unknown`), one line each. Before, it used "drops" and "never receives", which the report never prints.
