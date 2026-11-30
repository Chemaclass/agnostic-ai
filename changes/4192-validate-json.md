### General

- `validate --json` prints its issues and notes as one JSON document on stdout, in the `lint --json` format: `{version, command, findings}`, each finding with `code`, `severity`, `path`, `field` and `message`. An issue is an `error` finding and a note a `warn` finding. The exit code is the same as without `--json`, and `--json` with the deprecated `--fix` fails with AAI-302 (#4192).
- `validate --fix` prints its deprecation notice on stderr. Before, the notice went to stdout, ahead of the result (#4192).
