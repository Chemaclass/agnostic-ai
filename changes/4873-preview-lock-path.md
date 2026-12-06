### General

- `sync --dry-run`, `sync --plan`, `migrate --dry-run` and `packs apply --dry-run` now stop with the same message as the real run when `.agnostic-ai/.command-lock` is a folder or a pipe, instead of exiting 0. `migrate` checks only when a migration applies, and `packs apply` only when it would change a file (#4873).
