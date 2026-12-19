### By tool

#### Antigravity

- `hook run` runs an Antigravity command with `sh -c` on macOS and Linux and `cmd.exe /d /s /c` on Windows, the shells the hooks page documents, and no longer refuses shell syntax or Windows (#5371). The `cmd.exe` flags and the working directory stay assumed.

#### OpenHands, Augment

- `hook run` hands `cmd.exe` on Windows its command line unescaped, so a quoted path with spaces works (#5371).
