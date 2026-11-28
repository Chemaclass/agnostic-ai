### General

- A spec with a blank line above its opening `---` keeps its frontmatter. The block was read as body text, so a scoped rule applied everywhere and its `description:` line reached every tool, with no `lint` finding.
- `lint` no longer reports LINT013 for a rule whose `paths` and `globs` name the same patterns in a different order.
- LINT009 also checks the `Bash(...)` rules under `x-claude.permissions`, which sync writes into the same settings file.
- LINT017 names the config file that holds the entry: `agnostic-ai.local.yaml`, or the project config under the name it has on disk. `lint --files` on that file now shows it.
