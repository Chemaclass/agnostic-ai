### General

- `import --dry-run` ends as the import does when a spec it would write over is a link to a file Git ignores, or sits in a spec folder linked out of the project: with the import's `[AAI-203]` message and exit code, or with the plan under `--overwrite`. `--diff` shows that spec's current content as `(linked file not shown)` instead of printing text the import only compares (#4670).
