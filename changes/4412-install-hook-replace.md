### General

- `install-hook` replaces an existing Git hook whole, so a failed write keeps your hook as it was (#4412).
- A hook that is a hard link to another file becomes its own file when `install-hook` adds its block, and the other name keeps its old content (#4412).
- `install-hook` now fails on a hooks folder that is read-only, even when the hook file itself is writable (#4412).
