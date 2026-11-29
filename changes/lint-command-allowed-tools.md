### General

- `lint` and `sync` no longer warn that `allowed-tools` on a command "is not a key agnostic-ai reads" (LINT007) when Claude Code, CodeBuddy, Grok or Junie is a target the command reaches. Sync writes it there, so the warning and its "did you mean `tools`?" advice were wrong.
