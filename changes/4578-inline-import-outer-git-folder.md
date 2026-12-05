### General

- With `sync.resolve-imports: inline`, `sync` stops on an `@path` line that leads into a Git folder outside the project, such as `@../.git/config` of an outer repository, `@../other/.git/config` of a sibling clone, a bare clone, or a Git directory under another name, whose config can hold a remote URL with a token, and names the line's path; `lint` reports it as LINT053. A path above the project outside any Git folder still inlines (#4578).
