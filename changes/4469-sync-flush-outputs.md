### General

- `sync` on macOS and Linux saves the files it changed to disk before it returns, with a few drive flushes for the run instead of one per file, so a power cut right after a sync no longer leaves an output empty (#4469).
