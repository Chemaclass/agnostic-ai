### General

- `validate`, `lint`, `sync`, `compare`, and `view` stop with an error that names the file when a spec file is a pipe, socket, or device, instead of waiting on it for good, and when it is over 8 MiB, instead of reading it all into memory (#4621).
- `sync --user`, `view`, `overview` and `serve` no longer wait on a spec or skill file that is swapped for a pipe while they read it (#4621).
