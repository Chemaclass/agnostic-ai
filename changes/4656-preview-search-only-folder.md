### General

- `import --dry-run` and `use --dry-run` stop as the real run does on a folder you can enter but not list (mode 0300 or 0100), such as a skill folder or the project folder. The preview copy now holds what an importer opens there by name (`SKILL.md`, the config, `AGENTS.md`, and the tool paths it keeps), so the run in the copy reads them and fails on the folder walk with the real run's message. The preview used to plan a full run, or stop with another message (#4656).
