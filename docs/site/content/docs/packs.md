+++
title = "Spec packs"
description = "Install, update, and share collections of agnostic-ai specs you can reuse."
weight = 70

[extra]
group = "Workflows"
+++

# Spec packs

A pack shares agents, skills, rules, hooks, and MCP connections across projects. Keep the source specs in a Git repository or local folder.

## Install

Review the pack's instructions and scripts before using them.

```bash
agnostic-ai packs add github.com/obra/superpowers@v6.4.2
agnostic-ai packs add ./shared/security-rules
```

`packs add` copies the pack into `.agnostic-ai/packs/<name>/` and records its version in `agnostic.packs.lock`. Run it from the project root: it fails in a folder with no `agnostic-ai.yaml`. Then run `agnostic-ai sync` to generate its files for your tools. A project spec with the same name wins; see [which spec wins](#which-spec-wins).

<details>
<summary>Find example packs</summary>

## Packs you can install

Checked on 2026-10-03. Each repo keeps its skills in a root `skills/` directory.

- `github.com/anthropics/skills`: Anthropic's example skills. Installs as `skills`.
- `github.com/obra/superpowers@v6.4.2`: a development workflow skill set. Installs as `superpowers`.
- `github.com/vercel-labs/agent-skills`: Vercel's web and deployment skills. Installs as `agent-skills`.

</details>

## Apply to a project without agnostic-ai

Run `packs apply` from the project root to add a pack's MCP servers and skills to the tools already configured there.

```bash
agnostic-ai packs apply ./vendor/acme/agents-pack --targets claude,codex,cursor --dry-run
agnostic-ai packs apply ./vendor/acme/agents-pack --targets claude,codex,cursor
agnostic-ai packs apply github.com/acme/lib//agents/pack@v1.2.0 --targets claude,codex,cursor
```

The source is a local folder starting with `./`, or a Git repository, with a [`//` folder](#sources) to apply only that folder. Omit `--targets` to select tools from the project's native config files. Apply prints the targets, changes, and server commands. It writes MCP entries in supported JSON files and Codex's TOML config, then places skills in new native folders. Other formats and kinds are reported as skipped. Apply leaves the project's `.gitignore` and the pack's source files alone.

For Copilot, apply writes the `mcpServers` object in `.github/mcp.json`. If that file uses a top-level server map, move those entries into `mcpServers` before applying a pack.

Equal entries already in the project stay in place. A different server of the same name needs `--force` to replace it. Existing skill folders stay in place. Review the preview before applying a pack, since the coding tools can start the configured servers.

Use the source or the pack name with `--remove`. Sync-owned files stay with sync. Entries that changed after apply stay where they are, and the result tells you which ones it kept.

```bash
agnostic-ai packs apply ./vendor/acme/agents-pack --remove
```

Apply uses `.agnostic-ai/applied/` to track the entries it wrote. When you adopt agnostic-ai with `use`, it imports your other entries and keeps the native files in place. Follow its output to remove the applied entries, run `packs add`, and sync the configured project. To automate apply, pass `--json`. Each target has a file list and entries with their actions. Apply exits 0 when it finishes and exits 1 on a conflict or other refusal.

## Write and check a pack

Run `packs new` to create a pack folder, then `packs check` to validate it before you publish. Neither needs an `agnostic-ai.yaml`.

```bash
agnostic-ai packs new ./agents-pack
agnostic-ai packs check ./agents-pack
```

`packs new` writes a skill, an MCP server with [command candidates](@/docs/spec-format/mcps.md), and a README for your library's users. The folder must not exist or must be empty, and no existing file is replaced. The skill and the server take the folder's name; `--name` sets another one.

`packs check` loads the folder with the same link rule as `packs add`, parses the specs as `validate` does, and prints the findings of `lint`. Then it lists for each tool the specs it gets from `sync` and the ones it leaves out, with the reason, so you can see that Cursor gets the server and the skill while Aider gets neither. Pass `--targets` to list some tools only. It exits 1 on an error finding, on a link that leaves the folder, or on a file such as a FIFO that cannot be read as a spec, and `--json` prints the same data. It writes nothing and runs no command from the pack. The folder name must be a valid pack name, so it cannot start with a dot. [CLI reference](@/docs/cli-reference/maintain.md#packs)

## List, update, remove

```bash
agnostic-ai packs list
agnostic-ai packs update                # all packs, at the recorded commits
agnostic-ai packs update superpowers     # one pack
agnostic-ai packs update --latest        # move to the newest commit of each ref
agnostic-ai packs remove superpowers
```

`update` installs each Git pack at the lockfile's `sha`, even if its tag or branch has moved. It fails and leaves the lockfile unchanged when the remote no longer has that commit. `update --latest` fetches the newest commit of each pack's `ref`, prints the old and new commit, and records the new one. A local folder pack is copied again as it is now.

<details>
<summary>What update refuses to install</summary>

The lockfile comes from the repository, so `update` checks every entry before fetching replacements. It stops on a pack name that starts with a dot or is not a single folder name, on a Git source other than `https://`, `ssh://`, `git@host:path`, or a host path such as `github.com/foo/bar`, and on a [folder after `//`](#sources) that is not a path inside the repository. It skips a pack from a local folder outside the project and prints the `packs add` command that refreshes it; `packs update <name>` stops with that command instead. `packs add` refuses the same names and Git sources.

If you interrupt a fetch, the installed pack and its lockfile entry stay as they were. The next `packs add` or `packs update` clears abandoned staging folders and restores a saved previous pack when it can identify the destination and that folder is missing. If recovery needs your help, the error names the folder with the saved pack.

</details>

<details>
<summary>Share a pack, choose its source, and inspect its lockfile</summary>

## Sources

| Source           | Example                              |
|------------------|--------------------------------------|
| Git URL          | `github.com/foo/bar`, `gitlab.com/x` |
| Git URL with a tag or branch | `github.com/foo/bar@v1.2.0`          |
| Git over SSH     | `git@github.com:foo/bar`, `ssh://git@host/foo/bar`, each with an optional `@ref` |
| Folder inside a Git repository | `github.com/acme/lib//agents/pack@v1.2.0`, `git@github.com:acme/lib//agents/pack` |
| Local directory  | `./local/pack`, `file:///abs/path`   |

`packs add` refuses an `http` or `https` source with a user name or password in it, such as `https://TOKEN@host/org/repo` or `user:token@host/org/repo`, because the lockfile would record the token. Use a Git credential helper or an SSH source. An SSH source keeps its user name, as in `git@host:org/repo`; only a password in it is refused. A lockfile that already holds such a source still updates, and `packs list` shows the user part as `***`.

A local directory starts with `./`, `../`, `/` or `file://`. A bare name such as `mypack` is read as a Git host, so `packs add mypack` stops and asks for `./mypack` when that folder exists. A local directory takes no `@ref`: an `@` in its path is part of the path. The copy keeps each file's permission bits and leaves out `.git`. A link inside the pack is copied as the file it points to; `add` and `update` stop, and keep the installed pack, when a link leads outside the pack folder.

Write `//` and a folder after a Git repository to install only that folder, for a library that keeps its pack next to its code. The pack is named after the last folder, so pass `--name` when that is a common name such as `pack`:

```bash
agnostic-ai packs add github.com/acme/lib//agents/pack@v1.2.0 --name acme
```

The folder is a path inside the repository. `add` and `update` stop before changing a file when it is empty, starts with a slash or a drive letter, holds `..`, or has a part that starts with `-`. They also stop when the folder is a link that leads outside the repository, or when a link inside it leads outside the folder: a pack in a folder cannot read the rest of its repository. A link that stays inside the folder is kept. A local directory takes no `//`: it can already point at any folder. `packs apply` reads the same `//` source, as in `agnostic-ai packs apply github.com/acme/lib//agents/pack@v1.2.0`, and refuses every folder `add` refuses, before it clones or writes anything. The ref goes after the folder. Its `--remove` takes the same source, and each folder of one repository is its own source.

The link rule holds for a pack from Git too: `add` and `update` stop, and keep the installed pack and the lockfile, when the fetched pack holds a link leading outside it or into a `.git` folder. They also stop when a link in a spec folder points at a file the pack lacks, such as `rules/old.md` to a missing file, since `sync` would fail reading it. A link with a missing target elsewhere, such as under `docs/`, installs. `sync` stops on such a link in a pack an older version installed, and names it.

## Pack layout

A pack has the standard source layout at its root:

```
<pack>/
├── agents/
├── skills/
├── rules/
├── hooks/
└── mcps/
```

Leave out any directory you do not need. Spec front matter follows the [spec format](@/docs/spec-format/_index.md).

[Ship agent support with your library](@/docs/ship-agent-support.md).

## Lockfile

`agnostic.packs.lock` sits at the project root:

```yaml
version: 1
packs:
  - name: superpowers
    source: github.com/obra/superpowers
    ref: v6.4.2
    sha: 8ca22dba9a94f28898bbce59f2537ff4d87c747d
```

A pack from a folder inside a repository keeps the folder in `source`:

```yaml
  - name: acme
    source: github.com/acme/lib//agents/pack
    ref: v1.2.0
    sha: 5f1c9e0b7a3d4c2e8f6a1b0d9c8e7f6a5b4c3d2e
```

An older agnostic-ai reads the whole source as the repository, so its `packs update` fails in Git and installs nothing.

Commit it so teammates and CI install the same commits. The packs folder stays out of Git, so a fresh clone has the lockfile but no packs: run `agnostic-ai packs update` there before `sync`. Until then, `sync`, `sync --check`, `doctor --fix`, `use`, and `upgrade --requires` stop and name the missing packs instead of removing the files those packs generated. A lockfile that does not parse stops them too.

</details>

## Which spec wins

When two specs share a kind and name, the later one in this list wins:

1. Built-in specs (when enabled with `builtins`)
2. Pack specs
3. Your project specs
4. Your personal setup, which changes the winning spec field by field instead of replacing it (see [local overrides](@/docs/local-overrides.md))

To adapt a pack convention to one project, add a project spec with the same name. A project rule named `conventional-commits` replaces the pack rule with that name.
