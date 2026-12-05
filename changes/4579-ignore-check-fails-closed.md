### General

- Sync stops when Git runs inside a work tree but cannot say whether it ignores a linked spec target or an `@path` file, as in a checkout another user owns (`safe.directory`) or from a folder Git reads as a bare repository, instead of loading a file that may hold secrets. The error says Git could not check the file. Without Git, or outside a work tree, nothing changes (#4579).
