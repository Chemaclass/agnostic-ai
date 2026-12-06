### General

- `import --dry-run` and `use --dry-run` stop as the real run does on a skill folder you can enter but not list (mode 0300 or 0100): the preview copy now holds the files an importer opens there by name, such as `SKILL.md`, so the run in the copy fails on the folder walk with the real run's message. The preview used to plan a full run, or name the folder without the real run's `copy skill` step (#4656).
