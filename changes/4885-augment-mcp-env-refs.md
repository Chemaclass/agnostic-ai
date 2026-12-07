### By tool

#### Augment

- `sync` writes `${NAME}` and `${NAME:-default}` in MCP `env`, `headers`, `url` and `args` as given, instead of leaving the key or server out. Auggie 1.x expands them; 0.x does not (#4885).
