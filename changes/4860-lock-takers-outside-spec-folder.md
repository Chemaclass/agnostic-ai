### General

- `cleanup`, `revert`, `migrate` and `upgrade --requires` no longer write their lock file into a `.agnostic-ai` linked to a folder outside the Git repository that no `sync.allow-outside-folders` list allows. They refuse that folder first, as `sync` does, and the dry runs of `cleanup`, `revert` and `migrate` stop with the same message (#4860).
