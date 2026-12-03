### General

- When `sync --scope user` fails partway, it now puts back only the files it changed, replacing each one whole instead of rewriting it in place, so a full disk can no longer shorten a file the run never touched. A file another tool wrote during the run keeps its bytes, and the error names it and any other file the undo could not restore. With `--backup`, that file's new `.bak` stays, since it holds the only copy from before the run. Folders the run created are removed when empty (#4410).
