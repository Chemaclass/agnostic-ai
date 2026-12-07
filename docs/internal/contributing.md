# Development workflow

[Contributor docs](README.md) · [Setup and first contribution](../../CONTRIBUTING.md)

After building the CLI, use this page to choose checks and prepare a change.

## Development loop

Run the smallest relevant example while implementing, then run the required checks once the change is complete.

```bash
go run ./cmd/agnostic-ai validate
go run ./cmd/agnostic-ai list
go run ./cmd/agnostic-ai sync -t claude --dry-run
```

Use a temporary project when experimenting with imported or generated files. Adapter tests should pass a small bundle to `Emit`, then read the resulting files back from disk.

## Choose checks for your change

Review the whole diff against the PR base, including tests, fixtures, generated files, and embedded inputs. Run the checks in every applicable row below.

- Documentation, audit data, and source instructions use the focused checks for their changed inputs. Do not add a full local gate only to validate prose.
- Adapter, shared Go, or runtime behavior changes require `make ci-local`, plus applicable checks below that it does not cover. Unknown impact uses this full gate too.
- Classify test-only and fixture-only changes by the behavior they exercise. Rerun the affected checks; tests and fixtures for adapter, shared Go, or runtime behavior still require the full gate.
- Run expensive local checks serially, including across workers and worktrees. Use focused reproductions during diagnosis, then run the selected gate once the change set is complete. Check each command's own exit code, never a filtering pipe.

| Change | Checks |
|---|---|
| Adapter, shared Go, runtime behavior, or unknown impact | `make ci-local`; focused package and integration tests for the acceptance scenario |
| Inner edit loop, before the checks above | `make test-short`: skips end-to-end and timing tests, so it never replaces a gate |
| Concurrency | `make test-race` (included in `make ci-local`) |
| Dependencies (`go.mod`) or binary size | `make size-growth-check`: fails when this branch grows the binary more than 16384 bytes over where it left `origin/main` (CI checks the same on each PR). When the growth is worth it, set the bytes the PR needs in [`scripts/binary-size-growth`](../../scripts/binary-size-growth) and say why there. Leave [`scripts/binary-size-budget`](../../scripts/binary-size-budget) alone: it is the upper bound `make size-check` checks on `main` and at release, and only a release raises it. If a push to `main` goes over it before the next release, run `make size-budget` in a PR |
| Shell scripts or CLI end-to-end behavior | `make test-shell` (included in `make ci-local`, requires bashunit on PATH at the `BASHUNIT_VERSION` in [ci.yml](../../.github/workflows/ci.yml)) |
| Project setup, branch changes or package versions | `go test ./tests/integration -run TestProjectLifecycle -count=1`; Linux and macOS CI plus Windows smoke |
| Config struct or schema fields | `go run ./cmd/schemagen`; review the updated schema and include it |
| Project source specs or adapters | `go run ./cmd/agnostic-ai validate`, `go run ./cmd/agnostic-ai lint`, then `go run ./cmd/agnostic-ai sync` and `go run ./cmd/agnostic-ai sync --check`; review tracked output changes and keep ignored output ignored |
| Adapter output | Adapter tests and relevant saved expected output files (golden fixtures), including integration and round-trip tests; preview with `sync --dry-run` and follow [capability fixtures](../../.agnostic-ai/rules/capability-fixtures.md) when support changes |
| Playground or code used by WebAssembly (WASM) | `make playground-build`, then `make playground-serve` and exercise affected behavior in a browser; see [playground development](../playground/README.md) |
| Documentation or audit data | Check relative links, anchors, and changed data against its consumers; run existing checks for affected data and execute changed command examples in a temporary project |
| Docs site (`docs/site/`) | `make site-serve` to preview, then `make site-check` and `make site-test`, with the pinned Zola; count skipped tests, not only the exit code. See [Docs site](#docs-site) |
| Web client (`ui/`) | From `ui/`: `npm test`, `npm run typecheck`, then `E2E_PREVIEW=1 E2E_MOCK=1 npm run e2e`, which builds the client and serves it on port 4173. With that port taken, run `npm run build` and `AGNOSTIC_AI_API_URL=http://127.0.0.1:9 npm run preview -- --host 127.0.0.1 --port <port> --strictPort` (a dead upstream, as CI uses, keeps unmocked requests off a local server), then `E2E_BASE_URL=http://127.0.0.1:<port> E2E_MOCK=1 npm run e2e`. Without `E2E_MOCK=1`, the pages that read the bundled fixture fail. From the root, `make ui-build` and `make ui-check`, and commit `ui/embedded/`. For changes to API requests, also `make build`, then `npm run e2e:live` from `ui/`. See [the web client tests](../../ui/README.md#tests) |
| Companion (`companion/`) | `make companion-test`; for changes to its pages, `make companion-e2e` (one test: `E2E_ARGS='-g "name"'`), and `make companion-preview` to look at them in a browser; for changes to its Go handlers, its settings files or the CLI calls it makes, `make companion-e2e-live` (macOS, about 2.5 minutes, needs `sqlite3` and `ui/node_modules`; [what it stubs](../../companion/README.md#test-it)), which CI does not run. None of them proves native focus, window placement or the shortcut: check those with `make companion-run` on macOS. `make lint`, and so `make preflight` and `make ci-local`, also lints `companion/`; none of them runs its tests. On Linux that lint needs the companion's system packages: `pkg-config libgtk-4-dev libwebkitgtk-6.0-dev libx11-dev`. The nightly and manual CI run builds the release archives with `scripts/companion-release.sh` on macOS, as a tag does |
| Editor extension | Use Node.js 26 for VS Code builds; follow its [development guide](../../editors/README.md) and CI job |

`make preflight` covers formatting, lint (including `govet`, for the root module and `companion/`), and Go tests. It is useful during development but does not replace the full gate above. `make test` and `make test-race` run [`scripts/test-go.sh`](../../scripts/test-go.sh), which splits `internal/cli` into shards that run at the same time. `make ci-local` adds race tests, the CLI and WASM builds, the WASM tests, schema drift, source lint, shell tests, binary size, and editor checks. Use `SKIP_JETBRAINS=1` only when Java or Gradle is unavailable (`mise install` gets the pinned JDK), report the skip, and require JetBrains CI when its inputs changed. `make ci-local` skips the Web client and Companion pages jobs, the root and Companion `govulncheck` scans, the VS Code package step, the JetBrains plugin build and the pull-request-only plugin version-bump job. Neither command replaces applicable site checks or required remote CI.

Record the commands, results (including failures and skips), tested commit or tree, and relevant working-tree, generated, embedded, or external inputs. Include toolchain versions and environment limits that affect the result, without secrets. A binary used for sync must match its source and embedded inputs; rebuild it or use `go run` after those inputs change.

Reuse manual results when the inputs and environment still match. Check uncommitted files, local binaries, and external inputs separately from the commit SHA. Rerun the affected checks after edits to code, tests, or fixtures, including edits from a rebase, merge, or review fix.

Pass the selected checks before pushing. Resolve missing tools, skipped tests, and required CI that is pending or absent. Before merging, confirm the current PR head passed all required checks and any applicable remote OS checks below. Audit fixers stop at reviewable PRs. Merging requires explicit authorization through a merge workflow. Run the full local and remote gates before a release. [Release checks](../../.agnostic-ai/skills/cut-release/SKILL.md)

The [project lifecycle tests](../../tests/integration/project_large_lifecycle_test.go) use a generated project with 500 entries, temporary clones and linked checkouts, and a local test installer. They check initial setup, installation using saved package versions, branch changes, project checks, and migration plans that leave files unchanged. They do not connect to coding tools or call a model. On Windows, the launcher tries to save a failed command's result outside the project. Follow-up checks have time and output limits.

For a focused first-launch check, run `go test ./tests/integration -run '^TestProjectLifecycle_FirstLaunchAfterFreshInstall$' -count=1 -v`. It uses the same test installer and Windows launcher in eight small projects and stops at the first setup error. A pass only describes the new run.

`make lint` names the problem when `golangci-lint` is missing or not the pinned version; rerun `make tools` after the required version changes. A linter older than your Go toolchain can report a type-checking failure in files you never touched.

Pull requests and pushes to `main` run Go tests in six parallel Linux jobs. The workflow splits `internal/cli` and `tests/integration` by test name and runs the other packages together. All six must pass for the required `Test (ubuntu-latest)` check.

Nightly and manual runs add the full macOS suite and two Windows jobs. Windows smoke covers fresh package startup, handoff hooks, paths, import, and linked checkouts without the race detector. The local API job checks verification and the MCP lifecycle. Each Windows job has seven minutes, including setup. Dispatch `gh workflow run ci.yml --ref <branch>` before releases and for changes to paths, file watching, renames, permissions, or import.

A manual run with `-f full_windows=true` runs the optional Windows Go race suite. It skips the macOS Go suite and both Windows jobs, so a release still needs the plain run. It splits tests by package and name. Each shard has ten minutes, as do Linux and macOS Go jobs. The native Windows OpenCode and editor jobs have seven minutes. Editor jobs on pull requests run when their source or dependencies change. `Companion pages` and `Web client` run as separate jobs on every pull request and push.

## Docs site

The site is [Zola](https://www.getzola.org/), and `zola --version` must match `ZOLA_VERSION` in the [Makefile](../../Makefile) exactly. `site-serve`, `site-check`, and `site-build` refuse a different version. `mise install` gets the pinned Zola from [mise.toml](../../mise.toml). To run the pinned build without mise or without replacing your install, download that release and put it first on `PATH`:

```bash
gh release download v0.23.6 --repo getzola/zola --pattern '*aarch64-apple-darwin.tar.gz'
tar xzf zola-v0.23.6-aarch64-apple-darwin.tar.gz
PATH="$PWD:$PATH" make site-serve   # http://127.0.0.1:1111
```

**A mismatched Zola does not fail `go test ./...` locally; it skips the seven site build tests.** Run `make site-test` with the pinned binary before trusting a change under `docs/site/`. Pull request CI installs the pinned Zola in the `integration i-z` shard and sets `AGNOSTIC_AI_REQUIRE_ZOLA=1`, which turns those skips into failures.

`make site-serve` and `make site-build` generate current target counts from `adapters.Names()` and `config.DefaultTargets()`. The generated `docs/site/data/targets.toml` supplies the landing page counts; `docs/site/static/llms.txt` comes from `docs/site/llms.txt.tmpl`. After changing registered targets, defaults, or the text template, run `make site-generate` and commit the generated files. `make site-check` and `make site-test` reject missing or stale output without rewriting it.

The social preview image is rendered from `docs/site/og/card.html`. After editing the card, run `make site-og` (it needs Chrome or Chromium; set `CHROME` if it is not found). Platforms cache the image by URL, so a redesign ships under a new file name: change the default output path in `scripts/render-og-image.sh` so `make site-og` renders there, and update `image_url` in `docs/site/config.toml` and the image tags in `docs/playground/index.html`.

A long reference page can be split into a topic index (a hub): a folder with an `_index.md` (`template = "docs/hub.html"`, `hub = true`) and one page per topic, such as `cli-reference/` and `spec-format/`. Link to a topic page as `@/docs/<hub>/<page>.md#anchor`. The hub redirects old `#anchor` links from before the split to the topic page that now holds them. Add new hubs to the sitemap and `llms-full.txt` lists in `scripts/`.

Update Zola and `docs/site/templates/` in a separate change: bump `ZOLA_VERSION` in the Makefile, `.github/workflows/playground.yml` and `.github/workflows/ci.yml`, and `zola` in `mise.toml`, with the template edits, and compare `_site/` built on both versions.

## Conventions

| Topic | Convention |
|---|---|
| Format | `gofmt`; use `goimports` for import grouping |
| Dependencies | Prefer the standard library; justify new dependencies |
| Adapters | Stateless, constructed with `New()`; no imports between target packages |
| Shared output code | Put it in `internal/adapters/internal/emit/` |
| Tests | Behavior names; `t.TempDir()` and `testutil.Chdir(t, dir)` for filesystem tests; no external mocking libraries |
| Errors | Wrap with file or operation context and `%w` |
| Scope | One concern per PR; separate unrelated refactors |

## Generated project configuration

The repository's `.agnostic-ai/` specs generate root entry points and tool folders. Most output is ignored; the root `AGENTS.md` and `CLAUDE.md` and the Claude Code setup files are tracked. This repository syncs only Claude Code and Codex; adapter and integration tests cover every target. Edit specs and review any tracked output change after syncing.

After a sync, Claude Code, Codex and Gemini CLI format each Go file they edit with `gofmt -s -w`, through the [`gofmt-on-edit`](../../.agnostic-ai/hooks/gofmt-on-edit.yaml) hook. It runs on macOS and Linux; it has no Windows command. It needs `./agnostic-ai` from `make build`, or `agnostic-ai` on `PATH`. It formats files in this checkout and in other worktrees of this repository. The hook skips files it cannot format and never fails an edit, so `make fmt-check` stays the gate.

The repository's output ignore block is maintained by hand. Preserve hierarchical patterns such as `**/AGENTS.md` and the `!internal/adapters/*/testdata/**` exception that keeps saved expected output files (golden fixtures) tracked. Add new adapter paths to [.gitignore](../../.gitignore).

CI lints source specs. It does not run `sync --check` against a fresh checkout because generated files are not committed. After generating locally, `sync --check` can confirm local output matches the specs.

## Write documentation people can use

Start with the reader's task, one complete example, and a clear next action. Explain a term where the reader first needs it. Keep each fact on one canonical page and link to it from related guides.

Cut repeated benefits and cautions. Put edge cases in a named disclosure or focused reference page, while keeping limits that affect the example visible. Preserve the details in HTML and agent exports, and keep old links pointing to relevant content.

Verify examples in a temporary project. Describe what the generated files prove separately from what the coding tool does at run time.

## Documentation checklist

- New or changed flags, targets, or output fields: update the target's page under [targets](../site/content/docs/targets/_index.md) and [configuration](../site/content/docs/configuration.md), plus [target behavior](../site/content/docs/target-behavior.md) for cross-target notes and the [CLI reference](../site/content/docs/cli-reference/_index.md) for command changes.
- New or changed spec fields: update the matching page under [spec format](../site/content/docs/spec-format/_index.md).
- Config struct tag changes: regenerate [config.schema.json](../schemas/config.schema.json).
- New commands or visible behavior: update the matching capability or quickstart explanation in [README](../../README.md).
- User-visible changes: add a `changes/<slug>.md` file with the entry under `### General` or `### By tool` and its `#### <Tool>` heading ([format](../../changes/README.md)), instead of editing [CHANGELOG](../../CHANGELOG.md); a release folds the files into `[Unreleased]`. Follow [.agnostic-ai/agents/changelog-curator.md](../../.agnostic-ai/agents/changelog-curator.md) for entry format.

Keep tutorials focused on one working outcome. Put optional workflows in task guides and field details in references. Link to the main explanation instead of copying tables or setup instructions. Preserve existing page paths and section anchors when reorganizing docs.

## Before submitting

Review the diff for unrelated edits and generated files. Describe the final behavior and the checks you ran in the PR. Record design choices that need an explanation in the [decision log](decisions.md).

Read [build dependency checks](build-dependencies.md) for package integrity, repeating vendor load checks, and the evidence needed to review security alerts.
