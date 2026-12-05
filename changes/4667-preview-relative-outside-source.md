### General

- `import --dry-run` and `use --dry-run` plan the specs of a source folder set outside the project by a relative path, such as `sources.rules: ../shared/rules`, as the real run writes them, and stop where it stops on a spec there it would replace. They used to fail with a read error on that folder (#4667).
