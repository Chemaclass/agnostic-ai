### General

- `sync` stops on an `@path` line that `sync.resolve-imports: inline` copies when the path leaves the project and lands outside every Git repository, such as `@/etc/hosts` or `@../../.aws/credentials`, where no ignore rule can mark a file private. The message names the path and `sync.allow-outside-folders`, which allows a folder in `agnostic-ai.local.yaml`. A path into another Git work tree still loads under that repository's ignore rules (#4580).
- A file your own ignore rules ignore (`core.excludesFile` or `.git/info/exclude`) now counts as ignored even when a committed `.gitignore` re-includes it, or a folder above it, with a `!` line, so sync no longer copies such a file, such as `.env`, through a link or an `@path` line. A new file no rule ignores still loads (#4580).
