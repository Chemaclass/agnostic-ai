### General

- `verify --record` now checks that the result folder exists and is writable before any verifier runs, and the error names the folder. Before, a bad path failed only after every target was verified and the result was lost (#4201).
- `verify --record` now saves the result on file systems without hard links. An existing result is still never replaced without `--overwrite` (#4201).
