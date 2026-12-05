### General

- `sync` and `validate` stop with an error that names the file, its size and the limit when `AGNOSTIC_AI.md`, an overlay, a file an `@path` line imports, a hook script or `agnostic-ai.yaml` is over 8 MiB, instead of reading it all into memory (#4637).
