# Changelog

All notable changes to the agnostic-ai VS Code extension are documented
in this file.

## 0.2.0 (unreleased)

- The extension stays off in a workspace you have not trusted, so no check or language server runs the CLI there. It turns on when you trust the workspace (#4438).

- CodeLens and the render picker share the CLI’s target list. Saved config changes refresh the list, and the render command reports CLI errors (#4346).

- Problems shows lint findings for saved specs and project configuration. The configured CLI starts automatically, restarts when the project or binary changes, and stops on shutdown (#1983).

- Background drift checks run one at a time. Save bursts queue one follow-up, older results are ignored, and closing the workspace or disabling the extension stops the active check (#1984).

- The status bar shows failed checks with their reason in the tooltip. Invalid output and missing binaries get a useful message. A successful check clears the failure; ordinary drift keeps its file count (#1981).

- `agnostic-ai: Open canonical source` opens the spec behind a
  generated file. Run it from the command palette, the editor context
  menu, or the editor tab context menu. A file with one source opens
  it directly; a merged file such as `AGENTS.md` offers a picker with
  each spec's name and path.
- Sources come from `agnostic-ai why <file> --format json`, so
  configured `sources:` directories work. The reply is validated before
  any path opens.
- The project is the nearest directory holding `agnostic-ai.yaml` or
  `agnostic.config.yaml`, searched inside the file's own workspace
  folder, so multi-root workspaces work.
- A missing binary, a project that never synced, an untracked file, a
  deleted source, or an older CLI each get a message naming the fix.
  The command never runs `sync` for you.
- Projects configured with `agnostic-ai.yaml` work everywhere, not only
  in `Open canonical source`: activation, schema validation, the
  status bar, codelens, `Render current spec`, and the sync commands
  all accept it next to the legacy `agnostic.config.yaml`. When both
  exist, `agnostic-ai.yaml` wins, as it does for the CLI.
- `Render to <target>` offers the targets sync uses: a `targets:` list
  in `agnostic-ai.local.yaml` replaces the base list, and flow lists
  such as `targets: [claude]` are read (#1759).

## 0.1.0 — 2026-05-13

Initial release.

- Schema-backed editing for `agnostic.config.yaml` via the published
  JSON Schema.
- Command palette entries: `sync`, `sync --check`, `doctor --fix`,
  `status`, and `render current spec to a target`.
- Codelens above each spec: one `Render to <target>` action per
  configured target. Output streams to the **agnostic-ai** output
  channel.
- Status bar item polling `sync --check --json` for the current drift
  count. Click to run `sync --check` in a terminal.
- Settings: `agnostic-ai.binaryPath`, `agnostic-ai.driftPollSeconds`,
  `agnostic-ai.codeLens.enabled`.
- No bundled binary; shells out to whichever `agnostic-ai` is on
  `PATH`.
