### By tool

#### Antigravity

- `hook run` runs an Antigravity command with `sh -c` on macOS and Linux and `cmd.exe /c` on Windows, the shells the hooks page documents, and no longer refuses shell syntax or Windows (#5371). Only the working directory stays assumed.

#### OpenHands, Augment

- `hook run` hands `cmd.exe` on Windows its command line unescaped, so a quoted path with spaces works (#5371).
