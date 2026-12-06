### General

- `validate` and `sync` stop with an error that names the review spec, its `@path` line and the 8 MiB limit when the includes of all the review specs add up to more than that, instead of holding the file once for each spec and using gigabytes (#4755).
