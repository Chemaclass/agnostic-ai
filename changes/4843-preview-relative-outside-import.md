### General

- `use --dry-run` and the other previews now read a relative `@../` line, inlined with `sync.resolve-imports: inline`, from beside the project, as `sync` does. Before, they looked beside their temporary copy, so they refused a file `sync` reads and named a temporary folder in the message (#4843).
