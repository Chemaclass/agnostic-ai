### General

- `import --dry-run` opened through a folder link no longer fails with "no such file or directory" when a relative source folder climbs out of the project and back into it, such as `../proj/rules` for a project in a folder named `proj`. It now shows the plan the import writes (#4850).
