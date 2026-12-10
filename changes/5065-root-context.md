### General

- Ctrl-C or `SIGTERM` now stops the `git` calls of `install-hook`, `import reconcile`, `hook worktree-remove` and `hook worktree-refresh`, which then print `interrupted` and exit 130. Before, a signal sent to agnostic-ai alone, as a tool or a timeout sends it, left the `git` process running. A command that does not stop on the first signal yet ends on the second (#5065).
