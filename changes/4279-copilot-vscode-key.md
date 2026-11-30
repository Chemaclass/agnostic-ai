### By tool

#### Copilot

- `sync` no longer turns off `chat.useAgentsMdFile` when `outputs.copilot.file` moves Copilot's instructions off `.github/copilot-instructions.md`. VS Code reads only that native file, so turning the key off left VS Code chat with no instructions. A `false` an earlier sync wrote is removed (#4279).
