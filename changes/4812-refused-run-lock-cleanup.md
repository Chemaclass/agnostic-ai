### General

- `import` and `use` no longer leave `.agnostic-ai/.command-lock` and a `.gitignore` change behind when the config fails to load. `import` also takes them back when a guard refuses a spec and the run puts back its own writes (#4812).
