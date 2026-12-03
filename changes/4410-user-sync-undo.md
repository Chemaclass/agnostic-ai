### General

- When `sync --scope user` fails partway, it now puts back only the files it changed, replacing each one whole instead of rewriting it in place, so a full disk can no longer shorten a file the run never touched. A file another tool wrote during the run stays, and any file the undo could not restore is named in the error (#4410).
