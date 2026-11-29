### General

- `import --dry-run` prints only the plan. Before, it also printed `imported ...`, `seeded from ...` and `next steps: agnostic-ai sync`, as if the import had happened. It now ends with the command that writes the plan (#4189).
- `import --dry-run` lists only the files the import would create or change and counts the rest as unchanged, such as `dry-run: no file would change (4 unchanged)`. Before, a re-import that changes nothing listed every file as `would write`. The `--diff` total reads `N files checked (...)` (#4189).
- `import --dry-run` of an import that would stop on an edited spec marks it `would replace` (`replace` with `--diff`) and ends with `the import would stop: 1 existing spec needs --overwrite`. Before, the plan read like a clean import and `--diff` said `0 conflicts`. The counter of sources that disagree is now `source conflicts`. The exit status is still 1 (#4189).
- After a `sync`, a re-import that changes no spec says `no spec changed`, and `import --dry-run` of it reports no change. Before, the run said `next steps: agnostic-ai sync`, and the preview predicted a change to an MCP spec, and a conflict under `import all`, that the real run did not make (#4189).
- `import codex` no longer prints `skipped ... already exists` for a rule that sync itself wrote into an `AGENTS.md` nobody edited since (#4189).
- `import <unknown> --dry-run`, and a dry run in a folder with no config, print only the error. Before, they also printed `dry-run: 0 files would be written` (#4189).
- Every import source ends with one summary shape: only the kinds it held, in a fixed order, with the right singular, such as `imported 1 rule, 2 agents`, or `nothing to import from zed`. Before, each source listed its own kinds in its own order, zeros included (#4189).
- The `also detected` hints after an import leave out a tool an earlier import already read, and a tool whose folders hold only what `sync` wrote. The hint names the tool without a trailing slash (#4189).
- `import claude codex` no longer warns that `AGENTS.md` holds content the import did not capture when the codex step of the same run merges it. The help example no longer says a multi-source import is last-wins (#4189).
- `import claud` answers `did you mean claude?`, and `import Claude` imports claude. Before, both failed with the list of every source (#4189).
- `import` without a config prints `[AAI-003]` first and the `agnostic-ai init` advice once, as other commands do (#4189).
- `import reconcile` with an unknown revision fails with `revision "x" not found (--base)` and exit status 1. Before, it printed git's raw error and exited 128. An empty plan ends with `no upstream skill changes to reconcile`, and `--quiet` prints nothing for it (#4189).
