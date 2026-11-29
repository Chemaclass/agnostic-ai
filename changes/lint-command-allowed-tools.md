### General

- `lint` and `sync` no longer warn that `allowed-tools` on a command "is not a key agnostic-ai reads" (LINT007). Sync writes it to Claude Code, so the warning and its "did you mean `tools`?" advice were wrong.
