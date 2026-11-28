### General

- Sync keeps a local date or time in a TOML file it merges into, such as `.codex/config.toml` or `.grok/config.toml`. Away from UTC it rewrote `2024-01-02` as `2024-01-01`, and moved it again on every sync.
