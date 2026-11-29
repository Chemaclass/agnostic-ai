### General

- `cleanup` removes the `.bak` of an output that sync no longer writes, for example after you delete its spec. Before, that backup stayed on disk and `cleanup` reported 0 files.
- `cleanup --help` shows `--backups` as a flag that takes no value. Before, it read `--backups cleanup`.
- An unknown `--scope` value on a command that reads a project only, such as `cleanup`, `revert` or `status`, now answers `must be project`. Before, it listed `user` and `local`, which those commands refuse.
