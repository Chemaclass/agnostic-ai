### General

- `sync` on macOS and Linux saves the files it wrote to disk before it returns, with a few drive flushes for the run instead of one per file, so a power cut right after a sync that succeeded no longer leaves them empty (#4469).
