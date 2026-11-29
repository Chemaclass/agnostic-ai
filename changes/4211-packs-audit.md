### General

- `packs add git@host:org/repo` clones that address at its default branch. Before, the source was cut at the `@` and Git was asked for `https://git` on branch `host:org/repo`. `ssh://git@host/org/repo` without a ref is fixed the same way.
- `packs add ./my@pack` installs a local folder whose path holds an `@`. Before, the path was cut at the `@` and the folder was not found.
- A pack installed from a local folder keeps the execute bits of its files and no longer brings its `.git` folder along, so a skill script from a local pack can run after `sync`.
- `packs add mypack` stops at once with `mypack is a local folder; write ./mypack` when that folder exists. Before, the name went to Git as the host `https://mypack`.
- `packs add` fails with the missing config error in a folder with no `agnostic-ai.yaml` and names the enclosing project. Before, it installed the pack and wrote a lockfile and a `.gitignore` there. `packs remove` gives the same error for a pack that is not installed in such a folder.
- `packs update <name>` exits 1 with `not installed` when no pack is installed at all. Before, it exited 0.
- `--quiet` drops the success line of `packs add`, `packs remove` and `packs update`. `packs list` rejects an extra argument.
- `packs add` and `packs remove` end their success line with the `agnostic-ai sync` step that follows. A missing local source reads `./missing does not exist`, and a failed clone reads `git clone failed (see the git output above)`.
- `packs add`, `remove`, `list` and `update` have a description and examples in `--help`, with the accepted source forms and the `source@ref` syntax.
- `packs add` refuses an `http` or `https` source that holds a user name or password, such as `https://TOKEN@host/org/repo`, `https://user:token@host/org/repo` or `user:token@host/org/repo`, before it clones or writes anything, and names only the host. Before, a URL with a token and an `@ref` was written to `agnostic.packs.lock`. `packs list` shows a user part already in the lockfile as `***`. SSH sources keep their user name.
- `packs add` and `packs update` stop when a file link inside a local pack leads outside the pack folder, and keep the installed pack and the lockfile as they were. Before, the linked file was copied into the project, from anywhere on disk.
