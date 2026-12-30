### By tool

#### Gemini CLI

- The `memory` and `autosync` built-in hooks now run on Windows without PowerShell 7. Run `agnostic-ai sync` before any import (add `--scope user` for user-level hooks). Gemini CLI then shows its project hook warning once for the changed commands (#5526).
