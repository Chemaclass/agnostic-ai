### General

- `sync` and `lint` read a thousand files that `@path` lines import in under a second, instead of starting one Git process and listing every folder above the file for each one (#4754).
