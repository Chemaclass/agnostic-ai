### General

- `verify --record` now checks that the result folder exists and is writable before any verifier runs, and the error names the folder. Before, a bad path failed only after every target was verified and the result was lost (#4201).
- `verify --record` now saves the result on file systems without hard links. An existing result is still never replaced without `--overwrite` (#4201).
- `verify --help` now explains the `verify.command` setting with an example, the drift check that runs first, what the verifier gets on stdin, and the exit codes. `verify compare --help` lists the statuses and says that it exits 0 on a regression (#4201).
- `verify` without a configured command now names `agnostic-ai.yaml` and shows an example value in its error (#4201).
