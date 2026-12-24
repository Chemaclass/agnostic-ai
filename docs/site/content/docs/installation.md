+++
title = "Installation"
description = "Install agnostic-ai on macOS, Linux, or Windows, then verify and upgrade it."
weight = 10

[extra]
nav_title = "Install"
group = "Start"
scripts = ["assets/scripts/landing.js"]
next = "@/docs/getting-started.md"
next_label = "Set up your project"
+++

# Installation

## macOS companion

The Agnostic Companion disk image includes the web dashboard and the command line tool. Choose your Apple silicon or Intel download and follow the [Companion installation steps](@/docs/cli-reference/companion.md#install).

## Command line

Install the `agnostic-ai` command. It does not install any coding tool. npm needs Node 18 or newer; other methods ship a binary that needs neither Node nor Go. macOS needs 13 Ventura or later.

{{ <install_picker /> }}

The binary includes the browser interface, `agnostic-ai ui` ([reference](@/docs/cli-reference/serve.md#view)).

## Verify the install

```bash
agnostic-ai --version
# agnostic-ai version X.Y.Z
```

If the command is not found, open a new terminal or add the install directory to `PATH`. To prove where the binary came from, see [Verify a release](@/docs/verify-a-release.md).

Next: [set up your project](@/docs/getting-started.md), or [import](@/docs/migration.md) existing `CLAUDE.md`, `AGENTS.md`, or other tool files.

<details>
<summary>Upgrade agnostic-ai or pin a project version</summary>

## Upgrade

Run `agnostic-ai upgrade`. Package-manager installs upgrade through their package manager. See [upgrade and migrate](@/docs/cli-reference/upgrades.md#upgrade) for every option.

Update the companion and the CLI together, since the companion runs the CLI as its server. If you installed the companion app from the disk image, use **Check for updates** in its menu: it updates the app and its bundled CLI. For a terminal install, `agnostic-ai upgrade` updates both. If you used the install script on Windows, choose **Copy command** in the companion and run it in PowerShell instead. After a direct Homebrew or npm upgrade, run `agnostic-ai companion install` to bring the companion to the same release. See [upgrade the companion](@/docs/cli-reference/companion.md#upgrade-the-companion).

## Pin a version or directory

The install script reads two environment variables:

```bash
curl -fsSL https://raw.githubusercontent.com/Chemaclass/agnostic-ai/main/scripts/install.sh \
  | AGNOSTIC_AI_VERSION=vX.Y.Z AGNOSTIC_AI_INSTALL_DIR="$HOME/bin" bash
```

On Windows, download [`install.ps1`](https://github.com/Chemaclass/agnostic-ai/blob/main/scripts/install.ps1) and pass its options:

```powershell
.\install.ps1 -Version vX.Y.Z -InstallDir C:\tools\agnostic-ai
```

With npm: `npm install -g agnostic-ai@X.Y.Z`.

## Pin it per project

A JavaScript project can add the CLI as a dev dependency. Then every clone and CI job runs the release in the lockfile:

```bash
pnpm add -D agnostic-ai@X.Y.Z    # or npm install -D, yarn add -D, bun add -D
```

Then run `pnpm exec agnostic-ai upgrade --requires` (or your manager's equivalent). It raises `requires` to that release and keeps its form. Commit the config and dependency changes together. After a pull bumps both, run your package manager's install. See [`upgrade --requires`](@/docs/cli-reference/upgrades.md#upgrade-options) and [Node monorepos](@/docs/git-hooks.md#node-monorepos) for syncing on install.

</details>

## Optional extras

- Shell completion for Bash, Zsh, Fish, and PowerShell: [completion](@/docs/cli-reference/maintain.md#completion).
- The Claude Code [plugin](https://github.com/Chemaclass/agnostic-ai/tree/main/plugins/agnostic-ai) adds install, setup, import, and sync commands:

```text
/plugin marketplace add Chemaclass/agnostic-ai
/plugin install agnostic-ai@chemaclass
```

<details>
<summary>Install with Go or download an archive</summary>

## Other install methods

| Method | Instructions |
|---|---|
| Go | `go install github.com/chemaclass/agnostic-ai/cmd/agnostic-ai@latest`, with the Go version from [go.mod](https://github.com/Chemaclass/agnostic-ai/blob/main/go.mod) or newer. Put `$(go env GOPATH)/bin` on `PATH`. |
| Manual | Download your archive and `checksums.txt` from [GitHub Releases](https://github.com/Chemaclass/agnostic-ai/releases), verify the checksum, and put the binary on `PATH`. |

</details>

## Troubleshooting

<details>
<summary>npm reports a missing platform package</summary>

npm skipped the optional dependency that holds the binary (`--omit=optional`, or a lockfile from another platform). Reinstall with optional dependencies:

```bash
npm install -g agnostic-ai --force --include=optional
```

Drop `-g` for a project install. `--include=optional` overrides an `omit=optional` in your npm config. The CLI's error names the right form.

</details>

<details>
<summary>How the npm package works</summary>

- [`agnostic-ai`](https://www.npmjs.com/package/agnostic-ai) is the only package you install. It wraps six optional platform packages in the [`@agnostic-ai`](https://www.npmjs.com/org/agnostic-ai) organization.
- npm installs only the one for your OS and CPU, such as [`@agnostic-ai/darwin-arm64`](https://www.npmjs.com/package/@agnostic-ai/darwin-arm64).
- No install script downloads a binary, so `--ignore-scripts` does not block installation.
- Offline installs need both packages in the cache or mirror.

Set `AGNOSTIC_AI_BINARY` to an absolute path to run a binary the package does not ship.

</details>
