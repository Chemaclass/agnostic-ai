### By tool

#### Codex

- A hook with no `match` keeps running on every tool when another hook shares its command. It was narrowed to the other hook's tools.
- A blocking hook stays blocking when an `async` hook shares its command.
