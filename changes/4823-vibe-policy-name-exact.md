### By tool

#### Mistral Vibe

- An agent named `Ask` or `AUTO-APPROVE` is a normal agent: sync writes it and `import vibe` reads it. Vibe matches the approval policy names `ask`, `accept-edits`, `smart-approve` and `auto-approve` exactly, so only those four lower-case names are refused. `main` is still refused in any case (#4823).
