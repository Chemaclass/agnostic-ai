### General

- `sync` and `lint` stop with an error that names the import line and the limit when the `@path` lines that `sync.resolve-imports: inline` inlines add up to more than 8 MiB, instead of reading a file again for each line and using gigabytes (#4713).
