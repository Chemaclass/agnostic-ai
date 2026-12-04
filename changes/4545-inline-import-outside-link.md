### General

- With `sync.resolve-imports: inline`, `sync` stops on an `@path` line in `.agnostic-ai/AGNOSTIC_AI.md` or `.agnostic-ai/local/AGNOSTIC_AI.md` that leaves the project through a link, or leads into a `.git` folder inside the project, as it does for spec files, and names the link and where it leads, so no generated file, the Junie guidelines file included, receives the linked text. A path that leaves the project by its spelling, such as `@../CONVENTIONS.md` or an absolute path, still inlines, and `explain --inputs` no longer lists a refused path (#4545).
