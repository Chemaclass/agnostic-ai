### By tool

#### Copilot

- `sync` no longer turns off `chat.useAgentsMdFile` when `outputs.copilot.file` moves Copilot's instructions off `.github/copilot-instructions.md`. VS Code reads only that native file, so turning the key off left VS Code chat with no instructions. A `false` an earlier sync wrote is removed. An override spelled with different case counts as moved (#4279).
- `lint` and `explain --context` count what VS Code chat loads for Copilot: `.github/copilot-instructions.md`, whichever tool writes it, and `AGENTS.md` while `chat.useAgentsMdFile` stays on. A file moved elsewhere with `outputs.copilot.file` no longer counts (#4279).
