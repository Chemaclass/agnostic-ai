### By tool

#### Mistral Vibe

- Sync stops on an agent named `ask`, `accept-edits`, `smart-approve` or `auto-approve` (any case), in project and user scope. Vibe reads such a file as an override of that approval policy, not as an agent, and ignores it in a project's `.vibe/agents/`. Import notes such a file (#4680).
