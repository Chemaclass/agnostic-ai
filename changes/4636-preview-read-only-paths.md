### General

- On Linux and macOS, `import --dry-run`, `use --dry-run` and `init --from --dry-run` stop where the real run stops on a folder or file you cannot write, such as a read-only spec folder, `.gitignore` or project folder, with the same message. The preview copy used to give its owner write access everywhere, so it planned writes the real run could not make. The previews now also take the project lock in their copy, as `import` and `init --from` do first (#4636).
