### General

- `cleanup` removes the `.bak` of an output that sync no longer writes, for example after you delete its spec. Before, that backup stayed on disk and `cleanup` reported 0 files.
