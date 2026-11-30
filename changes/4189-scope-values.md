### General

- A `--scope` value no command knows lists only the scopes that command accepts, carries the flag error code `[AAI-302]`, and prints a fix line. Before, `import claude --scope bogus` said `must be user, project, or local`, although `import` refuses `local` (#4189, #4190).
- `new --scope` with a value that is neither a scope nor a rule directory carries `[AAI-302]` and prints a fix line, as other bad flag values do (#4189).
