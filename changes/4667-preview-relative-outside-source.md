### General

- `import --dry-run` and `use --dry-run` plan the specs of a source folder set outside the project by a relative path, such as `sources.rules: ../shared/rules` or `..`, as the real run writes them. They stop where the real run stops: on a spec there it would replace, or on a source folder it cannot create (a link to nothing, a file, a read-only parent), with the same message. They used to fail with a read error on that folder (#4667).
- `use --dry-run` names a spec it would replace in a source folder outside the project by its own path, not by the temporary copy it runs in.
