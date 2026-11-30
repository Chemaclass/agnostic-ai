### General

- `agnostic-ai use <tool> --dry-run` prints what `use` would do and writes nothing: the change to `agnostic-ai.yaml`, the import plan as `import --dry-run` prints it, and the files the sync would create, change, or remove, the `.bak` copy of each hand edit, and each old generated file it moves to a backup. It runs the real steps in a temporary copy of the project, so the plan lists the files the real run then writes. A run that would fail says so, shows the error, and exits 1 (#4188).
