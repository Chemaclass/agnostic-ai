### General

- `sync --except` naming every target fails with `--except leaves no target to sync` and writes nothing, at project and user scope. Before, it synced every target (#4190).
- `sync` warns about a hook `validate` rejects, such as an unknown event or a missing `event:`, naming the spec. The warning prints on stderr under `--quiet`. The first-sync list of what each tool reads, and `use`, leave out a hook with no event, which reaches no file (#4190).
- `sync --dry-run` prints files in the same order on every run, whatever `--jobs` is. Before, files of different targets interleaved differently each time (#4190).
