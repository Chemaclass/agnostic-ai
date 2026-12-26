# Issues and fix PRs

Read this before any GitHub write or `--fix` work. All paths are repository-root relative. `--no-file-issues` suppresses GitHub writes and fixers even when combined with `--fix`.

Default mode files confirmed issues and opens one maintenance PR when audit-owned files changed. Only `--fix` authorizes implementation or cosmetic documentation fixes. Finish coverage finalization before editing maintenance files or launching fixers.

## File actionable evidence

Refresh matching issue state and relevant comments before filing. Open findings are `still-open #N`; resolved gaps that return are regressions. Never file an unconfirmed finding.

Before issue creation, save the stable finding identity and intended issue title in a separate publication record in the run directory. Keep issue URLs and publication state there; never edit an evidence artifact whose hash the manifest has recorded. Use an existing stable signal ID when available; otherwise choose a durable identity from the target, native surface and vendor change. Include `Audit finding: <identity>` in the issue body and retain it across resumed research.

An interrupted or timed-out issue creation has an ambiguous outcome. Do not replay the write. Refresh matching remote issues and comments using that stable identity and inspect the complete matching body. A unique matching issue confirms publication; save its URL in the publication record. No match, several matches, an incomplete response or unavailable remote state leaves publication uncertain. Stop that write and report the identity and uncertainty for reconciliation. Research resume never retries external writes or promises exactly-once issue creation.

Create the `target-audit` label only if absent:

```bash
gh label create target-audit --description "Drift found by the target-audit skill" --color 5319e7
```

File most severe first, assigned to the current user (`--assignee @me`), labeled `target-audit` and `bug` for breaking findings or `enhancement` otherwise. Use a structured body argument or an exact Markdown file with `--body-file`.

Each issue must explain what changed, why it matters, current support, and the smallest next action. Include the vendor URL and exact quote, repository evidence linked to the audited commit, user impact, and reproduction. Keep evidence detailed enough to act without the ignored report.

For behavior claims, copy the applicable confirmation record from `.agnostic-ai/skills/target-audit/references/behavior-evidence.md` into the issue. Check the outcome, proof limits, and independent verdict before filing or assigning a fixer. Use the same template for the run record; do not replace its details with a link to an ignored file.

For multi-target findings, include one checkbox per target with its native path and implementation location. Identify the cheapest independent fix and why. A partial PR must not close the whole issue.

Include applicable checklist items, marking exclusions with a reason:

- Adapter emission, `caps.Supports`, and package doc comment.
- Import side when the affected config is read back.
- `docs/site/data/capabilities.toml`, the target page, and cross-target notes in `docs/site/content/docs/target-behavior.md`.
- Configuration/spec docs and schema when their public contract changes; README for visible behavior.
- A changelog entry file, `changes/<slug>.md` (see `changes/README.md`).
- Source-registry URL corrections, plus `scripts/target-audit/sources.lock` and `signals.tsv`.
- Target tests, `conformance_test.go`, `kitsink_golden_test.go`, and `tests/integration/fixtures/golden/<target>/`. Check whether a round-trip test exists; golden trees often exist without one.
- For a shipped built-in: per-target vendor evidence and a behavioral test, per `.agnostic-ai/skills/target-audit/references/builtins.md`. Hook capability alone never adds a target.
- `make playground-build` if capabilities change. The playground derives capabilities from the compiled registry; never add a second list.
- Build the current binary, sync generated outputs, review tracked changes, and verify `sync --check`. Keep ignored generated files ignored.

Design issues need the capability reference's evidence, representation test, independently verified semantics, and explicit decision question. Filing is not approval to implement a generic schema.

## Settle fix buckets

In every mode except `--no-file-issues`, give one maintenance PR ownership of changed `sources.lock`, source-registry corrections, `signals.tsv`, and triage or surface replay cases. Include it even when all findings are already tracked or the lock did not change. Under `--fix`, combine this work with the cosmetic docs bucket when one exists. Never assign the same file to two buckets.

The implementation buckets below apply only with `--fix`:

| Bucket | PR scope |
|---|---|
| Breaking | One PR per target and breaking finding |
| Missing-feature and degraded | One additive batch |
| Cosmetic | One docs PR, also owning any audit-maintenance edits |

Settle every bucket before spawning. Give each `adapter-fixer` the issue links and verbatim finding blocks, including vendor quote, repository line, and reproduction. If newer research changes the issue's conclusion, include the URL, extraction method, and command that establishes it. Do not ask fixers to trust a summary or infer one vendor's schema from another.

Every fixer must use a separate worktree branched from fresh `origin/main`. Use native worktree isolation when available; otherwise create the worktree before spawning and pass its absolute path as the exclusive edit location. Never let two fixers sync in one checkout. Respect the runtime's worker capacity and queue settled buckets when necessary.

Tell workers their ownership, that peers are working concurrently, and not to revert others' edits. A peer or orchestrator must not widen an active bucket. Later findings get another isolated task or are handled by the orchestrator.

## Validate and hand off

Acceptance is the smallest user-visible scenario that closes the issue. State it and non-goals before implementation. Preserve adapter independence and existing user files.

Follow `.agnostic-ai/agents/adapter-fixer.md` and the policy in repository-root `docs/internal/contributing.md`, section "Choose checks for your change", for check selection, serial execution across workers, evidence recording, and reuse. Pass the selected checks before pushing. Recheck the resulting inputs after rebasing; a stale binary gives false sync drift.

Fixers may reject a finding. Recheck their evidence; if wrong, explain what was missed on the issue and label it `invalid`. Do not reopen a disproved claim or force the proposed implementation.

Review completed diffs against the evidence. Open PRs with `Closes #N` only for fully resolved issues. Never merge or enable auto-merge.

When checking CI, use `gh pr checks N` and verify the current head SHA has actual checks. Missing checks or pending conclusions are not success. Read failing logs before retrying; check GitHub platform status when checks are absent or stale.

If an authorized rebase is needed, preserve both valid sides of shared docs and recompute counts from source. A clean merge can still leave duplicate table rows or contradictory prose; inspect both. Do not run merge-specific work merely because this audit opened several PRs.
