### General

- `import` and `use` no longer refuse an `agnostic-ai.local.yaml` linked to an ignored file in a project whose `.gitignore` did not list it yet. The run lists it in `.gitignore` before it loads the config, and now reads that new line, as the dry run does (#4839).
