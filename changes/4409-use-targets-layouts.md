### General

- `agnostic-ai use` and the first-sync picker now keep `agnostic-ai.yaml` valid whatever way the `targets` list is written: items at column 0, deeper indentation, a comment inside the list, `[a, b]` style or Windows line endings. A rewrite that cannot be checked leaves the file as it was and names the list to set by hand, and the file is replaced in one step.
