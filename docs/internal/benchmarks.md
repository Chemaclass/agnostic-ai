# Benchmarks

[Contributor docs](README.md)

Measure writing, comparing, and rendering output before and after changing frequently run code.

Most benchmarks are in `internal/cli/bench_test.go`, where they can call unexported sync functions. Find `BenchmarkImportWalks` in `internal/importer/bench_test.go`. Test projects use only Go's `testing` package.

## Run

```bash
make bench
```

That expands to:

```bash
go test -timeout 30m -run '^$' -bench . -benchmem ./...
```

At 100 and 500 specs, `BenchmarkCompare`, `BenchmarkGraph`, and
`BenchmarkLint` can run once per sample, and one run can differ from the
next by up to 3x. To compare a change, run each side with `-count=6` and
read the two outputs with `benchstat`.

Target one area or size while iterating:

```bash
go test -run '^$' -bench BenchmarkSyncEmit -benchmem ./internal/cli/
go test -run '^$' -bench 'Fingerprint' -benchmem -benchtime=100x ./internal/cli/
```

Benchmarks support local comparisons. CI uses separate checks.

To time the built binary end to end on the same test project (500 specs by
default), including process startup and git calls the benchmarks skip:

```bash
make bench-commands
scripts/bench-commands.sh --specs 100 --runs 5
```

It prints `<ms>\t<exit>\t<command>` per command, fastest of the runs.
`import all` runs last among the synced rows because it writes specs; with
`--runs` above 1, the later runs re-import a tree that already matches. The
script uses a separate copy of the project for the rows without `.sync-state`.
The final three rows measure `status`, `doctor`, and `sync --dry-run`
without `.sync-state`, as in a fresh checkout. A tracked hand-written
Claude launch configuration checks whether history identifies generated files. The no-ledger copy keeps Goose's generated plugin manifest on disk and leaves it out of the index, so the tracked leftover control is the VS Code settings file.

## Web client search

To time typing in the web client's Conversations search, with generated chats in headless Chromium, run from `ui/`:

```bash
npm run build && node scripts/bench-conversations.mjs
```

With Archived never opened, it prints the middle and slowest time from a key to the painted page at 50, 300 and 1,000 chats, and the number of page elements. Pass other sizes as arguments.

## Timed hook commands

The synced project has these rows. Each reads a checked-in JSON file from `scripts/bench-payloads/` on stdin.

| Command | Payload | Fixture |
|---|---|---|
| `hook paths --target claude` | `edit-spec.json` | A write to the first generated rule spec. |
| `hook mailbox --target codex` | `mailbox.json` | A prompt event for an empty mailbox. |
| `hook guard after-edit --target claude` | `edit-spec.json` | A rule spec edit that runs lint. |
| `hook guard after-edit --target claude` | `edit-note.json` | An edit to the fixture's `docs/bench-note.md`. |
| `hook guard stop` | `stop.json` | A stop event that runs the drift check. |
| `hook memory --target codex` | `memory.json` | A session start with a seeded project memory index. This hook reads the index from disk. |
| `hook approve --target claude` | `approve.json` | A read request in ask mode. The runner fills in the absolute fixture directory. |
| `project -- hook mailbox --target codex` | `mailbox.json` | The same empty mailbox through a local binary linked from `node_modules/.bin/agnostic-ai`. |

Both runners link the measured binary into a disposable mailbox project and set the `package.json` pin from that binary's reported version. Each hook row expects exit 0. The runners use temporary tool configuration and temporary files. Setup and payload rendering stay outside timing. Perl's bundled `JSON::PP` encodes the approval payload so fixture paths containing spaces or quotes still work.

## Record and compare built binaries

The existing fastest-run table remains the default. Recording needs Python 3.9 or newer (standard library only), Git, Go, and two built binaries. `specs=500` means 500 rules, 500 agents, and 500 skills, plus five each of hooks, MCP servers, and commands. `--specs 100` uses 100 of each of those first three kinds. Fixture construction still uses `TestWriteBenchFixture`; recording reuses the command list and synced/no-ledger setup from the table. Recording adds `--json` to doctor so its expected diagnostic failure can be checked; the legacy table keeps human doctor output.

Build the baseline from a known fetched main revision before measuring a candidate. Use the same compiler and build flags. Recordings check binary hashes and read Go's embedded compiler version, commit, and dirty flag. An embedded commit must match the supplied full revision. If build metadata lacks a commit, the revision is recorded as operator-supplied; provide `--baseline-dirty clean` or `--candidate-dirty dirty` when known, otherwise it stays `unknown`. A dirty binary records its commit plus its dirty state, not the full producing patch; retain that patch separately.

For example, from the candidate checkout, using new unused paths:

```sh
git fetch origin main
baseline_revision=$(git rev-parse origin/main)
candidate_revision=$(git rev-parse HEAD)
git worktree add --detach /tmp/agnostic-bench-main "$baseline_revision"
(cd /tmp/agnostic-bench-main && go build -trimpath -o /tmp/agnostic-bench-baseline ./cmd/agnostic-ai)
go build -trimpath -o /tmp/agnostic-bench-candidate ./cmd/agnostic-ai
scripts/bench-commands.sh --record /tmp/agnostic-command-recording \
  --baseline /tmp/agnostic-bench-baseline --baseline-revision "$baseline_revision" \
  --candidate /tmp/agnostic-bench-candidate --candidate-revision "$candidate_revision" \
  --machine local-desktop-1 --specs 500 --runs 6
scripts/bench-commands.sh --compare \
  /tmp/agnostic-command-recording/baseline.json \
  /tmp/agnostic-command-recording/candidate.json
```

Supply a stable machine label without private information. The recorder saves only selected OS, architecture, compiler, and supplied machine metadata, not the host environment or credentials. Timed commands and fixture sync use isolated HOME, USERPROFILE, APPDATA, LOCALAPPDATA, XDG, Codex, Claude, and agnostic-ai homes, ignore global/system Git configuration, and disable update checks. Before isolation, the recorder resolves the original GOCACHE, GOMODCACHE, and GOPATH. Only the fixture-generator subprocess receives those build paths; measured commands use isolated tool homes, including an existing private CODEX_HOME. Cache paths are not saved in recordings. No coding tool or model is started.

One invocation records both binaries. For each command it runs baseline then candidate as a warm-up, then alternates them for at least six measured pairs. Timing includes process startup and command execution. Fixture construction, restoration, and the per-command stderr progress line stay outside the timer. Warm-up timings remain in JSON but do not enter the summary.

Both binaries use the same active path. Before each call, the recorder restores either the synced snapshot or the no-ledger snapshot with its tracked hand-written launch configuration. Each scenario is loaded once into an immutable snapshot of paths, types, permissions, times, file bytes, and link targets. Restoration checks every regular file against cached bytes even when metadata matches, restores directory permissions and Git state, removes extra paths, and copies only missing or changed files. It reads written files back to verify them. Checking all active entries establishes the snapshot identity without a second full scan.

The retained fixture directory and hashes identify the input. Hashes cover directory permissions and file paths, types, permissions, and content. Both binary hashes are checked again before recording completes. Method `alternating-restored-tree-v3` identifies this protocol; older recordings cannot be compared with it.

`baseline.json` and `candidate.json` retain every measured duration in milliseconds, command arguments, expected and actual exit codes, warm-ups, binary identity, fixture hashes, and environment metadata. Hook rows also record their payload file name and the hash of its checked-in bytes.

Recorded `doctor --json` must exit 1 with a version 1 report, no reported errors or lint errors, and exactly five untrusted fixture Codex hooks. The synced scenario must report no drift. The no-ledger scenario must report exactly one zero-byte leftover, `.vscode/settings.json` under target `unledgered`. Each doctor sample retains its scenario, checked hook count, and expected write records. Configuration/read failures, unknown hook trust, missing JSON, and unexpected hook findings abort recording.

Every other command must exit 0. Unexpected exits, setup errors, rejected doctor reports, and timeouts abort recording. Errors include the last lines of command output, except on timeouts. Only the baseline binary syncs the fixture, so candidate output must match it byte for byte. A failed candidate `sync --check` is named in the error with its final output lines. Incomplete JSON records remain for diagnosis and cannot be compared. Expected failures are defined in advance, never inferred from the observed exit.

Comparison requires matching schema, measurement method, paired-session identity, environment (including compiler), fixture, command list, warm-up policy, and sample count. It rejects missing or malformed data and unexpected exits. Keep the pair from one recording session together; separate sessions do not prove alternation. A comparison returns success when its inputs are valid, regardless of timing differences.

Pairs recorded before the hook rows still compare with each other. This includes pairs recorded before `import all` and `explain --context` were added.

Each row shows sample count, median, minimum and maximum (the spread), candidate minus baseline in milliseconds, and that difference as a percentage of the baseline median. Positive differences mean more elapsed time. The raw samples remain in the JSON files. A range or slow sample is evidence to investigate, not a confirmed regression. Rerun anomalous observations as another complete paired session and retain both pairs with their exact commands, revisions, build flags, and machine label. These local measurements add no CI latency threshold or performance claim.

The normal shell tests run small synthetic recording controls, not the 500-spec benchmark:

```sh
python3 scripts/bench-recordings_test.py
make test-shell
```

## Mailbox hook startup

Run the mailbox benchmark with Python 3 and Node.js on `PATH`. Build both binaries from known revisions with the same Go version and flags. Pass the binary from current main as the baseline.

```sh
scripts/bench-commands.sh --project-mailbox \
  --baseline /absolute/path/to/main/agnostic-ai \
  --candidate /absolute/path/to/candidate/agnostic-ai --runs 15
```

Omit `--candidate` to record the baseline alone. Each binary runs `hook mailbox --target codex` directly and through `project --` with a native binary on `PATH` or the committed npm launcher installed under `node_modules`. The npm fixture pairs that launcher with a copy of the binary in a local platform package. The outer command starts from the native binary in both wrapper rows. These three subjects isolate the cost of the project wrapper and its choice of executable.

Each invocation reads the same Codex prompt event from stdin. The mailbox starts empty in a temporary home. The benchmark warms each row once, alternates baseline and candidate order on successive samples, and reports the median and range in microseconds per call. Setup and the shell-level hook probe are outside the timed call. Record the baseline revision, machine and toolchain with the table. Repeat the paired run if a reading is anomalous.

To time a published npm launcher, install the release in a separate temporary project and pass that project to the same benchmark. The additional row uses that release as the child for both outer binaries.

```sh
npm_project=$(mktemp -d)
npm install --prefix "$npm_project" --include=optional agnostic-ai@0.100.0
scripts/bench-commands.sh --project-mailbox \
  --baseline /absolute/path/to/main/agnostic-ai \
  --candidate /absolute/path/to/candidate/agnostic-ai \
  --published-project "$npm_project" --runs 15
```

To measure Unix process replacement separately, build an experimental binary from the cache candidate with only the final launch changed to `exec` in the project directory. Keep the executable, arguments, environment and inherited streams the same. Run it as `--candidate` with the ordinary cache candidate as `--baseline`. Check cancellation, signal exit status and errors when starting the command separately before considering that change for release.

## Built-in mailbox shell probe

Run the shell probe benchmark on Unix with Python 3.9 or newer and Node.js on `PATH`. Use a binary built from current main.

```sh
bench_output=$(mktemp -d)
python3 scripts/bench-project-mailbox.py --shell-probe \
  --baseline /absolute/path/to/agnostic-ai --runs 15 \
  --samples-file "$bench_output/samples.json"
```

- `status-quo` runs the frozen Codex user-prompt hook command, including executable discovery, `project --help`, and `exec`.
- `proposed` runs the same mailbox hook first and probes for `project --help` only after a failure.
- `baseline` invokes `project -- hook mailbox --target codex` directly with the same project, stdin, and target environment.

The native lane puts a copy of the binary on `PATH`. The source npm lane puts the same binary behind the repository launcher at `node_modules/.bin/agnostic-ai`. Add `--published-project /absolute/path/to/npm-project` to also measure an existing npm installation. The published lane keeps its packaged binary, so compare subjects within each lane.

Each lane uses an empty mailbox in a temporary project and warms each subject once. The sample order rotates and each timed call must exit zero with both output streams empty. The table prints the median and range in microseconds per call. The JSON file keeps samples in round order for paired differences.

Measured on December 4, 2026 on Darwin arm64 with Go 1.27.4 and Node 26.13.1. The native and source npm lanes used main at `ea2cf4b69`, which includes the probe cache. The published lane used `agnostic-ai@0.101.0`. Each lane ran 15 paired rounds. [Measurement notes](https://github.com/Chemaclass/agnostic-ai/issues/4449)

| Launcher | Status quo median (µs) | Proposed median (µs) | Direct baseline median (µs) | Median paired saving (µs) |
| --- | ---: | ---: | ---: | ---: |
| Native | 41,195 | 34,619 | 24,216 | 6,842 |
| Source npm | 527,554 | 352,914 | 345,786 | 170,904 |
| Published npm | 843,989 | 674,845 | 666,968 | 156,067 |

The shipped hook keeps the shell probe. On native v0.82.0, both forms exit 1 and print the upgrade message. The run-first form also exposes the older parser error. Removing `exec` can affect signal and timeout handling. Autosync's silent fallback and Windows PowerShell behavior need separate verification before changing those hooks.

On v0.82.0 the run-first failure path added a median 5,618 µs over 15 native pairs (range 4,247 to 8,490 µs). Combining that penalty with the 6,842 µs native success saving gives a timing crossover near 55% failures (`saving / (saving + penalty)`). This estimate uses two native versions and applies only to the measured paths.

## What it covers

| Benchmark | Path |
| --- | --- |
| `BenchmarkSyncEmit` | Select every target and render its specs without writing files. Measures the main computation in `sync`. |
| `BenchmarkSyncFull` | Run `sync` completely: write changed files, distribute entry points, update the generated-file record, and save state. Measures a repeat sync. |
| `BenchmarkSyncOutsideRepository` | `BenchmarkSyncFull` at 10 specs, serial, in a folder outside any Git repository. `status-quo` starts Git for every sync status question; `proposed` skips the questions that must fail. |
| `BenchmarkSyncInsideRepository` | The same sync after `git init` in that folder. Shows that a repository pays nothing extra for the skip. |
| `BenchmarkLayoutAtFresh` | Read the repository layout around a folder (`internal/gitquery`) in a work tree, a bare repository and a folder outside any repository. See [Git outside a repository](#git-outside-a-repository). |
| `BenchmarkSyncCheck` | Run `--check` by rendering and comparing output with files that already match. |
| `BenchmarkLoadProject` | Load the project once: parse the config, resolve the spec layers, and load every spec. One `sync` invocation loads the project once. |
| `BenchmarkLoad` | Load one project config with `config.LoadWithAccess` (`internal/config`), for a base file alone and with `agnostic-ai.local.yaml`: read, shape checks, decode, and every validation. Its Git query holds a preview answer for the folder, so no run starts Git. |
| `BenchmarkLoadDecodeOnly` | The lower bound for `BenchmarkLoad`: read the base file and decode it, with no checks. |
| `BenchmarkWatchResync` | One `sync --watch` event for a rule saved without changes, so the pass writes nothing: the current path, which loads the project to pick targets, again in the pass, and parses the config to refresh the watch list, versus one load handed to the pass, and the pass alone over the same targets. |
| `BenchmarkEntryPointRender` | Render entry-point content and remove identical copies across targets. |
| `BenchmarkFolderFingerprint` | Calculate the content hash for a shared-skills folder (`folderFingerprint`). |
| `BenchmarkCompare` | `compare claude codex` against a synced tree: every agent, skill, and rule emitted alone to both targets. |
| `BenchmarkGraph` | `graph` edges against a synced tree: every spec emitted alone to every target. |
| `BenchmarkExplain` | `explain` for one rule against a synced tree: every target rendered with and without it. |
| `BenchmarkExplainContext` | `explain --context` for Claude and Codex, without and with `--file`, against a synced tree: each rule rendered alone to find its output. Baselines are one render of the whole bundle and one render of one rule; `µs/rule` divides the command's time by the rule count. |
| `BenchmarkExplainFile` | `explain --file` for Claude and Codex against a synced tree, with the same baselines as `BenchmarkExplainContext`. |
| `BenchmarkImportWalks` | Import in a project of 1,000 and 8,000 directories: the OpenCode skill import and the link check and the codex, cursor, warp, opencode, and factory importers in order, against one bare directory walk. `walks/op` counts the whole-project walks one run made. |
| `BenchmarkLint` | The full project `lint` report, with and without holding the sync record. See [Lint sync record](#lint-sync-record). |
| `BenchmarkLintVSCodeProjection` | The held lint report's projection of the two files VS Code reads. See [VS Code input projection](#vs-code-input-projection). |
| `BenchmarkValidate` | Every issue `validate` reports (`validate`), and the cost of rendering every target, which its case-only collision check adds where letter case does not count (`render`). |
| `BenchmarkAgentPermission` | Build one Kilo agent permission map: compiling each wildcard pattern on every comparison versus the per-pattern cache, cold and warm, and a matcher with no regular expression, across narrow and wide tool lists with and without project rules. |
| `BenchmarkFrontmatter` | Render one frontmatter block: encoding each value alone versus encoding the whole map once with `FrontmatterStyled`, and plain `yaml.Marshal`, for agent, skill, and styled metadata. |
| `BenchmarkRewriteHookRoot` | Rewrite one hook command below a Git root: finding the root before reading the command versus finding it only when needed with `RewriteHookRoot`, and a root found once, for commands with no reference, a native variable, and a Git root. |
| `BenchmarkNoteDroppedSkillFields` | Check 100 skills for dropped fields with `NoteDroppedSkillFields`, which renders and parses each skill, versus the render alone. |

## Read the output

```
BenchmarkSyncEmit/specs=100-14   26   45589017 ns/op   80354676 B/op   317246 allocs/op
```

- `ns/op`: nanoseconds per call. Divide by 1000 for `μs/call`.
- `B/op`, `allocs/op`: bytes and allocations per call, from
  `b.ReportAllocs()`.
- `specs=N`: the spec-count parameter. Each fixture holds N rules, N
  agents, and N skills plus a fixed handful of hooks, MCPs, and commands.
  The suite tests sizes of 10, 100, and 500. The end-to-end `BenchmarkSyncFull`
  stops at 100 to limit disk writes.

Every benchmark builds its fixture, then calls `b.ResetTimer()` so setup
is excluded from the timing. Fixture content is fixed per index, so
numbers are comparable across runs on the same machine.

## Three subjects

`BenchmarkFolderFingerprint` includes two comparison versions. Add a third when proposing a change:

- `status-quo`: `folderFingerprint`, the current implementation. It feeds each entry into the hash calculation.
- `baseline`: `naiveFolderFingerprint`, the direct uncached version that
  concatenates every entry into one buffer before hashing. It sets the lower bound for comparison.

Before changing frequently run production code, add a `proposed` sub-benchmark beside these two. Run all three to find when the proposed version becomes faster. Keep the benchmark after the proposal closes so later runtime or compiler changes can be measured against it.

## Lint sync record

`BenchmarkLint` times the same report twice on a synced project with Copilot enabled. `status-quo` lets render callbacks read `.sync-state` on demand. `proposed` reads it once for the report. `BenchmarkSyncCheck` gives the cost of a full render and compare at the same spec counts.

```bash
go test ./internal/cli -run '^$' -bench '^(BenchmarkLint|BenchmarkSyncCheck)$/^specs=(100|500)$' -benchtime=200ms -count=6 -benchmem
```

Record `µs/call` for all three subjects at each size. Divide `ns/op` by 1,000.

The after-edit hook and doctor's spec health section use the same report. `why` uses the ledger it already read to render the trace and show the last sync time. For a newer ledger version, `why` checks the timestamp against the raw file because the version error can mask a decode error.

Profile the held report to see how much time the VS Code projection still takes.

```bash
lint_profile_dir=$(mktemp -d)
go test ./internal/cli -run '^$' -bench '^BenchmarkLint$/^specs=500$/^proposed$' -benchtime=5x \
  -cpuprofile "$lint_profile_dir/cpu.pprof" -o "$lint_profile_dir/cli.test"
go tool pprof -top -cum -focus 'lintScopeReport|collectLintScopeReport' \
  "$lint_profile_dir/cli.test" "$lint_profile_dir/cpu.pprof"
```

## VS Code input projection

`BenchmarkLintVSCodeProjection` uses the synced all-target fixture at 100 and 500 specs. Claude writes `.github/copilot-instructions.md` through a `rules-file` override, and Copilot's own entry point moves to `COPILOT.md`. The fixture exercises prediction of an adapter-written input alongside the root `AGENTS.md`.

- `status-quo` runs the full projection with the sync record already held, as in `lint`.
- `proposed` renders only the fixture's known writers of either native input. It retains the full target configuration, reruns collision planning and collects the projected bytes. An untimed full render supplies the writer set. The benchmark checks the two inputs against the full projection before timing.
- `baseline` reads the matching files from the entry points already rendered by the caller. It misses the instructions Claude writes for Copilot.

```bash
go test ./internal/cli -run '^$' -bench '^BenchmarkLintVSCodeProjection$/^specs=(100|500)$/^(status-quo|proposed|baseline)$' -benchtime=200ms -count=3 -benchmem
```

The timer starts after initial sync, project loading, the record hold, and the caller's entry-point render. The limited render measures the cost when writer identities are already known. It excludes the full render used to find those writers. Real projects can change which adapter writes either path through output overrides and need collision checks that include other outputs. The benchmark does not establish a general replacement for those checks.

## Git outside a repository

`BenchmarkLayoutAtFresh` in `internal/gitquery/gitquery_bench_test.go` compares three ways to read the repository layout:

- `status-quo`: the earlier read, kept in the test file. It asks for the top level first, so a bare repository or a folder outside any repository fails and starts a second Git process.
- `proposed`: `LayoutAtFresh`, which asks for the top level last. A bare repository still prints the other answers before Git fails, so one process answers every case.
- `baseline`: one `rev-parse` whose output is thrown away, the cost of a single Git process.

Each process costs about 8 to 10 ms on an Apple M4 Pro with Git 2.54.0, so `outside` and `bare` drop by about half and `worktree` stays the same. `BenchmarkSyncOutsideRepository` and `BenchmarkSyncInsideRepository` each run two subjects. `status-quo` turns off the skip in `runGitWithin` (`internal/cli/sync_report.go`), so the sync status helpers start Git as before; `proposed` keeps it on. Neither subject brings back the second `rev-parse` of the earlier layout read; `BenchmarkLayoutAtFresh` measures that. Outside a repository `proposed` gains less than the layout read because the rest of sync dominates; inside a repository the two subjects match.

```bash
go test -run '^$' -bench 'BenchmarkLayoutAtFresh' -benchmem -count=6 ./internal/gitquery
go test -run '^$' -bench 'BenchmarkSync(Outside|Inside)Repository' -benchmem -count=6 ./internal/cli
```

## Profiling a slow sync

Use the benchmark suite to measure frequently run code in this repository. To diagnose a slow `sync` in another project, such as a large repository or a particular adapter, use these two optional tools without setting up benchmarks.

`--profile <file>` (or `AGNOSTIC_AI_PROFILE=<file>`) writes a
`runtime/pprof` CPU profile of the whole run. It uses the Go standard-library profiler
only and is off by default. Read it with the standard tool:

```bash
agnostic-ai sync --profile cpu.prof
go tool pprof -top cpu.prof
go tool pprof -http=:0 cpu.prof   # flame graph in the browser
```

`sync -vv` shows elapsed time for every target, so you can identify a slow adapter without a profile. This runs sync again:

```
✓ synced 2 targets · 52 created · 3 updated · 260ms
Target  Created  Updated  Unchanged  Time
claude       12        3          0  42ms
codex        40        0          2  210ms
```

Each target's time measures its emit call. With `--jobs > 1`, these times overlap and do not add up to the total run time.

The flag lives on the root command (`internal/cli/root.go`): profiling
starts in the persistent pre-run hook and stops in the persistent post-run
hook, so the profile covers a completed run. The per-target stopwatch wraps
the emit call in `emitTargetsConcurrent` (`internal/cli/sync_emit.go`).

## Staged checks in a large repository

`BenchmarkSyncCheckAgainstIndex` measures the production `sync --check --against index` command in process, including the Git commands it starts and work in temporary checkouts. Setup is excluded. Each fixture has exactly 23,000 tracked baseline files, three targets (Claude Code, Codex and Cursor), scoped rules, shared skills and one asset per skill. The 100- and 500-spec cases count rules plus skills, split equally, rather than N copies of each spec kind. Source files span roughly 1,100 package directories so previous-state directory discovery has representative work.

Fixture setup sets repository-local `core.autocrlf=false` and `core.symlinks=true` on every operating system. This lets Git export the shared-skill links as links, including on Windows. Before timing, setup records the Git setting and checks one linked skill's staged mode and target, then uses `checkout-index` outside the fixture to verify Git restores the link and its body/assets. If sync cannot create symlinks, its real-copy fallback remains valid and all controls still run. No global Git setting changes.

Merge the benchmark setup before changing the implementation. Measure the merged current-main revision first, record its commit and Go version, and use the same machine and fixture method for the later change. Keep raw samples and rerun anomalous results. No latency threshold decides whether a run passes.

```sh
go test ./internal/cli -run '^TestStagedCheckBenchmarkControls$' -count=1
go test ./internal/cli -run '^$' -bench '^BenchmarkSyncCheckAgainstIndex$' -benchtime=1x -count=6 -benchmem -timeout 30m
```

Six controls run at both sizes:

| Case | Staged change | Expected check |
| --- | --- | --- |
| clean | None | Pass |
| yaml-comment | Comment added to configuration | Pass, rendered content unchanged |
| semantic-config | Claude rule output directory changed without staging new output | Fail |
| spec-change | One rule changed; correct output exists only in the working tree | Fail |
| deleted-output | One generated rule removed from the index but left on disk | Fail |
| deleted-spec | One source rule removed while its generated output remains tracked | Fail, history-based leftover detection retained |

The small regular test runs these controls without building the large fixture, verifies the expected result, and checks unchanged index and working-tree status. Every expected failure must report output that differs from the specs, including each large-fixture benchmark iteration. Git or filesystem errors fail the benchmark rather than becoming timing samples. Fixture setup verifies that the generated rule used by the deleted-output control is tracked. No agent tools, servers or package installation run.

For built-binary measurements or CPU profiles, export one fixture into a new empty absolute directory. The export test is skipped unless explicitly requested:

```sh
fixture=$(mktemp -d)
AGNOSTIC_AI_STAGED_BENCH_FIXTURE="$fixture" \
AGNOSTIC_AI_STAGED_BENCH_SPECS=100 \
AGNOSTIC_AI_STAGED_BENCH_CASE=yaml-comment \
go test ./internal/cli -run '^TestWriteStagedCheckBenchFixture$' -count=1 -v
```

The exported fixture is retained. Choose `100` or `500` and any case from the table. Its Git history and staging are part of the scenario. The fixture config has no release requirement so comparison binaries use the same inputs. Use isolated temporary HOME, CODEX_HOME and AGNOSTIC_AI_HOME directories for each built-binary comparison to exclude user configuration. Disable update checks with `AGNOSTIC_AI_NO_UPDATE_CHECK=1`. Record binary hashes, producing commits, build flags, compiler versions, exact commands, exit status and stdout/stderr. Alternate the baseline and candidate on this same retained fixture with one warm-up and six measured calls per binary. Time only the calls, not fixture construction.

Profile a separate call on that fixture with the matching built binary:

```sh
(cd "$fixture" && /absolute/path/agnostic-ai sync --check --against index --profile /absolute/path/staged-comment.prof)
go tool pprof -top /absolute/path/agnostic-ai /absolute/path/staged-comment.prof
```

The profile command returns nonzero for expected failure cases. Keep its actual exit status and use profiles outside the fixture; profiling overhead does not belong in latency samples. Compare the unchanged and comment controls before attributing cost to historical rendering. If CPU samples leave most elapsed time unexplained, capture bounded Git subprocess and filesystem stage timings before choosing an optimization. The safe boundaries are `enterAgainstTree`, `sameInputs`, `renderRef`, `checkoutPaths`, recollection and cleanup in `internal/cli/sync_against.go`. Full local and operating-system checks remain required for a later implementation touching these paths.

## Which process holds a thread

`BenchmarkHolders` in `internal/conversations/holders_bench_test.go` measures how a scan asks which Codex thread locks and `cursor-agent` chat stores a running process holds. It needs `lsof`, writes a folder of old locks plus 20 recent ones, and holds one old lock open itself:

- `cutoff`: the locks written in the last week, named to `lsof`. It misses the old held lock, so an old open thread showed as closed.
- `per-file`: every lock named to `lsof`, 128 at a time.
- `under-folder`: one `lsof +D` run over the folder, then a check that `lsof` could reach each lock: one `lstat` per lock and one open per folder. This is the `lsof` reader's scan since [#3527](https://github.com/Chemaclass/agnostic-ai/issues/3527). With `/proc` mounted, Linux checks process file handles directly.

Measured 2026-11-17 on an Apple silicon Mac, `-benchtime 5x`, in milliseconds per scan:

| Old locks | cutoff | per-file | under-folder |
|---:|---:|---:|---:|
| 100 | 119 | 133 | 114 |
| 1,000 | 115 | 1,074 | 123 |
| 5,000 | 115 | 5,352 | 172 |

Each `lsof` run costs about 120 ms whatever it is asked, because it reads every process. Naming files only adds runs. One folder read stays near the cost of the old cutoff and still finds a held lock of any age. The reach check alone costs about 6 ms for 5,020 locks.

## Reading and pruning the marks

`BenchmarkDecodeMarks` in `internal/conversations/prune_bench_test.go` reads a marks file of 2,000 entries, as every scan does:

- `status-quo`: a plain decode that drops the fields it does not know.
- `proposed`: one strict decode that fails on an unknown field, and only then a second pass that keeps them. This is what the scan uses since [#3540](https://github.com/Chemaclass/agnostic-ai/issues/3540).
- `baseline`: a check that the bytes are JSON, with no decode.

`BenchmarkPruneMarks` is the pass over the same 2,000 marks once a store was read in full, when nothing changes.

Measured 2026-11-17 on an Apple M4 Pro, Go 1.27.4, `-count 6 -cpu 4`, on a busy machine, in milliseconds per read:

| status-quo | proposed | baseline | prune pass |
|---:|---:|---:|---:|
| 1.23 | 1.56 | 0.24 | 0.23 |

The prune pass reads the marks twice: once to find the stores whose missing marks are due a save, so they are saved in one write, and once to age them. The strict pass adds about 0.3 ms a scan at 2,000 marks, against about 120 ms for one `lsof` run in the same scan. A first try that decoded every entry twice took 3.5 ms.

## Listing Claude Code transcripts

`BenchmarkListTranscripts` in the same file lists 5,000 transcripts in 100 project folders, each session with its own folder beside it, as every Claude Code scan does:

- `status-quo`: `filepath.Glob(projects/*/*.jsonl)`, which skips a folder it cannot open without saying so.
- `shipped`: `listTree`, which also says whether every folder was read, so a scan can prove it listed the whole store. It compares a name with a plain suffix or equality check and joins a path only for a match.
- `baseline`: a bare `os.ReadDir` walk with a suffix check and no error checks.

Measured the same day, `-count 6 -cpu 4`, in milliseconds per scan:

| status-quo | shipped | baseline |
|---:|---:|---:|
| 11.5 | 7.7 | 7.4 |

A first `listTree` that ran `filepath.Match` on every name and joined every path took 11.6 ms. `cursor-agent` chat stores use the same walk.

## Stamping the stores for a search

`BenchmarkSearchFirstPage_CursorAgentChats` in `internal/conversations/cursor_agent_bench_test.go` times one first-page search request over 2,000 `cursor-agent` chats, on a scanner that already read them once:

- `status_quo`: `Stamp` for the list tag, then `Scan`, which globs and stats every store file again for its search key.
- `proposed`: `TakeStamp` for the list tag, then `ScanStamped`, which keys the search on that stamp. This is what the server uses since [#3623](https://github.com/Chemaclass/agnostic-ai/issues/3623).
- `direct`: `Scan` alone with no tag, the floor of any stamp sharing.

Measured 2026-11-19 on an Apple M4 Pro, `-benchtime 20x -count 6`, on a busy machine, in milliseconds per request:

| status_quo | proposed | direct |
|---:|---:|---:|
| 380 | 311 | 303 |

The search still stamps the store files once after its read, to catch a write made during it. A new scanner per request reads every store cold, about 14 seconds here, which `BenchmarkScan_CursorAgentChats/uncached` already times.

## Counting today's tokens

`BenchmarkTokensToday` in `internal/conversations/tokens_bench_test.go` times a refresh of the first page while one session is written to, as the list does every five seconds while a session works. The store holds 150 quiet sessions and 4 sessions written today, each with a 20 MB transcript and 10 subagent files of 2 MB written in the last minute, about 168 MB in all. The first session also holds 600 small subagent files that stopped writing, as a long session does. Two fixtures set when they last wrote:

- `old`: yesterday, so they are not counted today.
- `idle`: an hour ago, so they are counted but not read again.

Subjects:

- `status-quo`: `Scan` with no token figures.
- `proposed`: the same, then `FillTokens` with its read positions and subagent listings kept from the last refresh. Between full listings it checks only the subagent files written in the last two minutes. This is what the server runs since [#4950](https://github.com/Chemaclass/agnostic-ai/issues/4950).
- `walk`: `proposed` with a full listing of every subagent folder, which the server does once a minute or when a folder changes.
- `direct`: the same, then `FillTokens` with nothing kept, a full read of today's files.
- `cold`: `FillTokens` alone on a new server, per byte of today's files.

Measured 2026-12-10 on an Apple M4 Pro, Go 1.27.4, `-count 6`, load 2 to 9 (other builds started during the run), medians in milliseconds per refresh:

| Fixture | status-quo | proposed | walk | direct |
|---|---:|---:|---:|---:|
| `old` | 1.48 | 2.49 | 3.53 | 90.9 |
| `idle` | 1.62 | 1.90 | 5.84 | 120.2 |

`cold` took 89.7 ms, 1.9 GB a second.

`proposed` runs on a fixed clock, so it never reaches the minute that forces a full listing: it stands for the refreshes between full listings. There, kept positions and listings add 1.0 ms (`old`) and 0.3 ms (`idle`), under the 2 ms limit set before the change. The `old` figure is noisy: its first three `proposed` runs met a load spike, and the last three were within 0.3 ms of `status-quo`.

The refresh that does the full listing costs more: 5.84 ms against 1.62 ms on `idle` (+4.2 ms) and 3.53 ms against 1.48 ms on `old` (+2.1 ms), both above the 2 ms limit for that one refresh. Before the listing was kept, every refresh paid it (+2.4 ms with 600 old files at load 9 to 16).

The web client refreshes every 5 seconds while a local session works (`cpuRefreshSeconds`) and every 30 seconds otherwise (`WORKING_REFRESH_MS` in `ui/src/components/Conversations.tsx`). Averaged over a minute:

| Refresh interval | Refreshes per minute | `old` per refresh | `idle` per refresh |
|---|---:|---:|---:|
| 5 s | 12, one full listing | +1.1 ms | +0.6 ms |
| 30 s | 2, one full listing | +1.5 ms | +2.3 ms |

At 5 seconds both fixtures stay under 2 ms. At 30 seconds `idle` averages above it, though that is 4.5 ms of extra work a minute.

Crossover: the first fill costs the same cold read, about 90 ms, with or without the kept positions, and every later refresh saves 88 to 118 ms against a full read, so the cache pays for itself from the second refresh. A full read on each refresh would add 90 to 120 ms. The first fill reads about 1.9 GB a second, about 0.18 s for the 336 MB a real store wrote on one busy day, under the limit of 1 s per 300 MB. Lines without `"usage"` (Claude Code) or `"token_count"` (Codex) are skipped before they are decoded; a probe on the real store took twice as long without that check.

### Codex subagent threads

Since [#5094](https://github.com/Chemaclass/agnostic-ai/issues/5094) a Codex row adds the rollouts of every subagent thread below it that was written today. The `codex*` fixtures of the same benchmark add, beside the 150 quiet Claude Code sessions, a Codex thread with a 20 MB rollout and subagent threads below it, while one subagent rollout written today is appended to:

- `codex`: 50 threads of 1 MB written in the last minute, two levels deep, and 10 of 1 MB last written yesterday.
- `codex-chain`: 700 threads of 4 KB in one chain, each spawned by the one before.
- `codex-unlinked`: 700 threads of 4 KB under the row, after one entry whose source is not valid JSON. The working count is then unknown.
- `codex-review`: the same 700 threads after one review thread, whose entry names no parent. It is skipped and the working count is still known.

Subjects:

- `scan`: `Scan` with no token figures.
- `status-quo`: `FillTokens` counting the row's own rollout only, as before #5094.
- `proposed`: `FillTokens` adding the threads below, read positions kept.
- `direct`: `proposed` with nothing kept, a full read of today's rollouts.

These four reuse the kept Codex read, so they time the fill alone. The `reread/` subjects read the Codex thread index again on every refresh, as after it changed, so they also time finding the threads below and the working count.

Measured 2026-12-10 on an Apple M4 Pro, `-benchtime 30x -count 6`, other builds running, medians in milliseconds per refresh:

| Fixture | scan | status-quo | proposed | direct | reread/scan | reread/proposed |
|---|---:|---:|---:|---:|---:|---:|
| `codex` | 0.92 | 0.92 | 1.04 | 32.1 | 1.22 | 1.33 |
| `codex-chain` | 0.95 | 0.97 | 2.00 | 27.7 | 3.33 | 4.38 |
| `codex-unlinked` | 0.94 | 0.97 | 2.00 | 27.8 | 2.44 | 3.73 |
| `codex-review` | 0.93 | 0.96 | 1.97 | 27.6 | 3.41 | 4.49 |

The `codex-unlinked` row was timed when its first entry was a review thread, which then took the same path as invalid JSON. Since [#5103](https://github.com/Chemaclass/agnostic-ai/issues/5103) the entry is invalid JSON, and a rerun on the same day gave 0.93, 0.97, 1.93, 27.6, 2.53 and 3.65 ms, with `codex-chain` at 3.45 ms for `reread/scan` (3.33 in the table). The `codex-review` row comes from that rerun. A review thread costs what any other thread does: the 700 lock files are checked again, as in `codex-chain`.

A refresh between index reads stays within 2 ms of the scan it follows: +0.12 ms for 50 threads, +1.05 ms for 700, one file check each. A refresh that reads the index again adds the same fill on top of its own scan: +0.11 ms and +1.05 ms. The 10 rollouts not written today are never opened. Kept positions save 26 to 31 ms against a full read on every refresh, so they pay for themselves from the second refresh.

The first version of #5094 walked each thread up its chain, so a 700-deep chain took 17.6 ms per index read (`codex-chain/reread/scan`); walking down from each row once takes 3.33 ms. It also checked every lock file after an entry it could not read, for a count it then dropped: 3.12 ms against 2.44 ms now (`codex-unlinked/reread/scan`). It opened rollouts not written today on a cold fill: `codex/direct` took 36.6 ms against 32.1 ms now.

## Time a contributor task in a hosted agent

Use a disposable clone of this repository. Start one session in a fresh hosted Linux environment and a second with its prepared environment reused. Give each session its own branch at the same starting commit. Record the provider, environment, tool versions and how you established the cache state. Keep the model, prompt, permissions and test command the same.

In the clone root, use `cd -P .` to resolve directory links before setup and verification. Run the install commands from [.agnostic-ai/environments/dev.yaml](../../.agnostic-ai/environments/dev.yaml) in the clone. Verify the checked-out revision with `git rev-parse HEAD` and the built CLI's revision with `go version -m ./agnostic-ai`. Check both the committed and generated working files before starting the task, in a shell that stops on failure:

```sh
set -e
./agnostic-ai sync --check --against HEAD
./agnostic-ai sync --check
```

Record any drift before repairing it. In a disposable clone with no intended local edits, run `./agnostic-ai sync` to regenerate ignored outputs, then repeat both checks. A stale tracked output in the commit needs a corrected commit. Provision additional tools when the task's [required checks](contributing.md#choose-checks-for-your-change) need them.

For a repeatable Go task, start from `47e82b256` and reverse the production hunk below in the disposable clone, keeping its regression test. Commit that change and use its SHA as the base for both runs.

```sh
git show 6547c04a5 --format= -- internal/adapters/header/header.go > header.patch
git apply --reverse header.patch
rm header.patch
go test ./internal/adapters/header -run '^TestWith_EmptyFrontmatterInsertsBelowIt$' -count=1
```

The test should fail at this point. Ask the agent to place the generated header below empty Markdown frontmatter, changing only `internal/adapters/header/header.go`. Give it the base SHA and the test command. Apply each returned diff to its own clean checkout of that base, or check out the returned commit. Run the same test and record the revision and exit code.

For each run, record submission, first execution, setup completion, first passing task test and availability of the reviewable diff. Include retries, repeated installs, manual steps and any billed usage the provider reports. Mark unavailable observations as unknown. Keep one-time dashboard setup separate. Use a matched rerun to check any change aimed at the slowest repeated step.

Local control on Darwin arm64 with Go 1.27.4 at `47e82b256`: the committed files passed. The working-tree check reported drift in the ignored `.claude/settings.local.json` after the install hook. Using the macOS temporary directory through its physical path and its symlink reproduced the difference. Regenerating and checking from the same physical path cleared it. Appending a line to `AGENTS.md` made the check exit 1 and restoring the file made it pass. The regression test exited 1 with the production hunk reversed and 0 after restoring it. [Hosted measurements are tracked in #4032](https://github.com/Chemaclass/agnostic-ai/issues/4032).

### Hosted pilot on November 26, 2026

Two sequential Claude Code 2.1.332 launches requested the personal pilot branches at `2c86deb30` in the same Default environment. Both workers reported Linux x86_64 and Go 1.27.4. Each checkout had a seed commit, no Git remote and no copy of the requested commit. The first run stopped there. The second brief added a recovery step to clone the public branch and verify the base SHA.

| UTC event | First run | Recovery run |
|---|---|---|
| Local CLI launch, before the folder trust prompt | 15:50:56 | 15:53:05 |
| Provider session created | 15:51:11 | 15:53:23 |
| First timed shell command | 15:52:17 | 15:54:23 |
| Named test failed | 15:52:24 on seed checkout | 15:54:31 on requested base |
| Named test passed | No pass | 15:54:44 |
| Result delivery | No diff | 15:54:50 push refused, HTTP 403 |

The recovery run reached a passing test in 99 seconds from launch. It also passed the header package tests and committed the one-file fix as `070034eadc44443f728e6f2802472f9077aee7ac` in its worker. The Git proxy said the repository was outside the session's authorized repository set. Replaying the edit from the transcript on a fresh local clone reproduced the failure before the edit and both passes afterward.

For a repeat, attach this repository as a session source and verify the base before editing. Record an observable cache marker for the first and reused environments. These runs exposed neither cache state nor billed usage. The launch-to-first-command interval includes trust confirmation and provider startup. The runs establish no cache speedup or time to a remotely available diff. [Pilot evidence](https://github.com/Chemaclass/agnostic-ai/issues/4032)
