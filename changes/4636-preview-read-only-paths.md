### General

- On Linux and macOS, `import --dry-run` and `use --dry-run` stop where the real run stops on a folder or file you cannot write, such as a read-only spec folder, `.gitignore` or project folder, with the same message. The preview copy used to give its owner write access everywhere, so it planned writes the real run could not make. `import --dry-run` now also takes the project lock in its copy, as `import` does first (#4636).
