### General

- `sync --scope user` quotes an output path that holds a control character, such as an escape code in a user skill folder name, in its dry-run, `--plan` and adoption lines, its `--diff` create and remove lines, its `-v` summary and its `--check` report (#4794).
- `import --dry-run --diff` and `migrate --dry-run` quote each changed line that holds a character a terminal acts on, as `sync --dry-run --diff` does, and `migrate` quotes the paths it names. Other lines print as before (#4794).
