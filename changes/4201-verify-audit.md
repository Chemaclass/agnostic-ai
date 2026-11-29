### General

- `verify --record` now checks before any verifier runs that the result folder exists, is writable and, for a new result, supports the hard link used to save it. The error names the folder. Before, a bad path failed only after every target was verified and the result was lost (#4201).
- `verify --help` now explains the `verify.command` setting with an example, the drift check that runs first, what the verifier gets on stdin, and the exit codes. `verify compare --help` lists the statuses and says that it exits 0 on a regression (#4201).
- `verify` without a configured command now names `agnostic-ai.yaml` and shows an example value in its error (#4201).
- `verify` now exits 1, not 255, when a signal ends the verifier. The error names the signal and the recorded outcome stays `execution_error` (#4201).
- `verify compare` text output no longer prints an elapsed difference for a target that is in only one file, prints `verifier unknown` when a record has no verifier identity, leaves out the CLI, configured model and harness when a record does not hold them, and ends with a count line such as `1 regression, 1 missing target`. The `--json` output is unchanged (#4201).
