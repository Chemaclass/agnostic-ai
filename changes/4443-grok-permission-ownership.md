### By tool

#### Grok

- `sync` no longer deletes a permission rule you wrote in `.grok/config.toml` when a spec that also listed it drops it. Sync removes only the rules it added. A rule an earlier version already recorded as its own stays recorded that way (#4443).
