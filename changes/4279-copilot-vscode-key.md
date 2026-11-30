### By tool

#### Copilot

- `sync` no longer turns off `chat.useAgentsMdFile` when `outputs.copilot.file` moves Copilot's instructions off `.github/copilot-instructions.md`. VS Code reads only that native file, so turning the key off left VS Code chat with no instructions. A `false` an earlier sync wrote is removed (#4279).
- `lint` counts the files VS Code chat loads in Copilot's instructions budget when `outputs.copilot.file` points elsewhere: the native `.github/copilot-instructions.md` another tool writes, plus `AGENTS.md` (#4279).
