### General

- Every flag misuse now carries the `[AAI-302]` code and a `fix:` line, so `agnostic-ai explain AAI-302` applies and scripts can key on the code. Before, many of them printed a bare line. This covers:
  - flags cobra cannot parse: an unknown flag, a flag with no value, and a value of the wrong type such as `approvals log --since yesterday`;
  - a missing required flag, such as `hook worktree-refresh --repo .` without `--worktree`, and flags that cannot go together, such as `-q -v`, `project --check --bootstrap` or `revert --only claude --except codex`;
  - a `--scope` value a command does not take;
  - a text flag passed with an empty or blank value, or a list flag with a blank occurrence or comma element, such as `--only ""`, `revert --except claude --except ""`, `--only "a,,b"` or `verify --record ""`, which most commands read as the flag left out (except `--profile`, `--dir` on `serve`, `view` and `mcp tools`, `hook run --prompt`, and `--target` on the hooks agent tools run on every event, which falls back to `$AGNOSTIC_AI_TARGET`);
  - a bad `--addr` or `--switch-back` address, a `--ui` or `--dir` path that is missing, names a file or runs through one, and `--cloud-sessions` without `--scope user` on `serve`, `view` and `mcp tools`;
  - the flag checks of `hook run` (including a PreToolUse hook run without `--edit`, `--bash` or `--payload`, and an input a target's event cannot take, such as a Cursor shell hook without `--bash`), `hook paths` (including a `--target` it cannot read), `explain --file` (including a path outside the project), `verify --record`, `memory import` (including a `--path` that is missing or no folder), `graph`, `approvals log`, `mailbox`, `new --dir`, `new --scope user`, `project` (including a hook memory flag it cannot parse), `import reconcile --map`, `migrate --only`, `lint`, `doctor --checks`, `doctor rtk`, `init --gitignore`, `init --preset`, `upgrade --version` with a value that is no release version, and `packs add` without a `--name` it needs or with a `--name` that is no valid pack name.

  The message text is unchanged apart from the code. An unknown command, a wrong number of arguments, `project -- project` and a `--ui` folder serve is not allowed to read keep their errors.
- `hook run`, `why` and `graph` word a bad `--format` value the way `sync --check` does: `--format: expected "text" or "json", got "x"`.
