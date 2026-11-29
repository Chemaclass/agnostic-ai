### General

- `why` on a shared root file such as `AGENTS.md` now names every configured tool that reads it: `adapter: codex (also read by: cursor)`. `--json` gains a `readers` array for these files, and `target` is unchanged (#4196).
- `why` on a path no tool writes no longer tells you to run `sync` to emit it. The error now says whether the file exists, names `agnostic-ai.yaml` as the project config, and for a folder lists the generated files inside it (#4196).
