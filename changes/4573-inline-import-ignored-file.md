### General

- `sync` stops on an `@path` line that `sync.resolve-imports: inline` copies when it names a file Git ignores, such as `.env`, and names the generated file and the path, so no generated file receives the ignored text. `lint` reports it as LINT053. The rule holds for both instructions files, the personal `.agnostic-ai/local/AGNOSTIC_AI.md` included, for a file above the project, and for a name in another letter case that the disk opens as the ignored file. A tracked file still inlines. Without Git, nothing changes (#4573).
