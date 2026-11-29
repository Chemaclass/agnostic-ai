### General

- `why` on a shared root file such as `AGENTS.md` now names every configured tool that loads it at session start: `adapter: codex (also read by: cursor)`. `--json` gains a `readers` array for these files, and `target` is unchanged (#4196).
- `why` on a path no tool writes no longer tells you to run `sync` to emit it. The error now says whether the file exists, names `agnostic-ai.yaml` as the project config, and for a folder lists the generated files inside it (#4196).
- `why` on a generated file that is not on disk yet now adds `status: not written; run agnostic-ai sync`, or names a tool that would write it once in `targets`. A folder at the path is reported as in the way. `--json` gains an `exists` field, and `blocked_by` for such a folder (#4196).
