---
name: handoff
description: Write or resume a session handoff between AI tools.
---

# handoff

Write or resume a portable session handoff when the user requests it. Choose the mode from the request: "write a handoff" writes; "resume" or "continue where Codex left off" reads. An explicit argument can select the mode, but is never required. Do not read a handoff at session start without a request. Writing a handoff ends this session's work. A handoff is for the next agent that continues the work; for a summary for people when the work ends, use the `wrap-up` skill if it is installed. To start a second task in its own conversation while this one goes on, use the `side-conversation` skill if it is installed. To continue this task in a cloud session that goes on without this computer, use the `cloud-handoff` skill if it is installed.

Resolve the current project root, including when this skill is installed globally. For root lookup, use canonical paths for the current directory, candidate ancestors, and the effective global source root (`AGNOSTIC_AI_HOME` when nonempty, otherwise `~/.agnostic-ai`). Find the nearest ancestor containing `agnostic-ai.yaml` or the legacy `agnostic.config.yaml`, but exclude the effective global source root: its home config never identifies a project. If none exists, use `git rev-parse --show-toplevel` for the current checkout. Do not replace a configured subproject root with its Git worktree root. Use portable Markdown.

## Task store

Run `git worktree list --porcelain` to find the main checkout (the first entry), live branches, and their absolute worktree paths. Preserve the project path relative to its Git checkout: a configured subproject uses the same relative path in the main checkout. The shared store is `<main checkout>/<project path>/.agnostic-ai/local/handoffs/`.

Use one `<branch-slug>.md` per branch. The branch-slug replaces each character outside `[A-Za-z0-9._-]` with `-`; the real `branch:` header is the key. Read an existing file's header before overwriting it. If a different branch has the same slug, ask which task to keep and wait for the answer. For detached HEAD, use `detached-<full HEAD>` as the key and add `detached: true` to the worktree header. A named branch `detached` keeps its real branch key.

Resolve existing parent directories before checking the destination. Use `git check-ignore -q -- <absolute file>` in the checkout that owns the store, and refuse tracked files or symlinks. If the main checkout is bare, the shared destination is not ignored, or its write fails, fall back to the current project's `.agnostic-ai/local/handoffs/`. Apply the same ignore and symlink checks to the fallback. If neither store is safe, report the failure and leave the handoff pending. Never change ignore rules or write a public handoff to get past this check.

Legacy `.agnostic-ai/local/HANDOFF.md` and `.agnostic-ai/local/HANDOFF.auto.md` in the current project still work as fallback handoffs.

## Write

1. Select the current branch, or the branch the user names in "write a handoff for <branch>". Match that branch to its entry in `git worktree list --porcelain`. For a live branch, gather its HEAD with `git -C <worktree> rev-parse HEAD` and working changes with `git -C <worktree> status --short`. For the current branch use `git branch --show-current`, `git rev-parse HEAD`, and `git status --short`. If the named branch has no live worktree, report it as removed and ask which checkout state to record.
2. List the delegates, background agents, shells and external jobs this session started, including any started by its delegates. Use this session's launch records and job IDs to identify them. Ask each delegate for its state and to hold further changes. If it cannot reply, gather what you can from its worktree and check output. Add one row per delegate under In progress, using the columns below. Mark unknown values explicitly. Omit the table when there are no delegates.
3. Fill the template below from the current session and the selected worktree's Git state. Record the actual tool, UTC date, branch, HEAD, absolute worktree path, status (`active`, `blocked`, or `ready`), and PR (`#N` or `none`). Do not infer a PR from network calls.
4. State the goal, acceptance criteria, completed work, unfinished work, and next steps. Separate unresolved decisions from settled ones. Include changed files and uncommitted work where they help the arriving tool continue. Under Verify, record checks already run and checks still needed. Include the full findings of completed reviews in the note, with secrets redacted. List owned jobs with their IDs or ports and mark stops as pending until confirmed.
5. Keep a soft cap of 100 lines. Cut Gotchas before cutting Next steps. Never write secrets, tokens, or `.env` values. Never read or write any tool's own memory store.
6. Create the chosen store with private permissions (0700). Set a private umask (077), create a unique temporary file in that same folder, and write the full note to it. Set the temporary file to mode 0600 before an atomic rename to the final path. A new note overwrites only the same branch's previous handoff; preserve that note if writing or renaming fails. Remove only the temporary file you created. Never truncate the destination in place.
7. Only after the note is safely renamed, stop each live delegate and background job on that list except those the user asked to keep. Check for reviews that finished during the write and capture their full findings before releasing their handles. Verify each stop and refresh the note with the same private atomic write. Record what stopped, what the user kept and what could not be stopped, with its ID or port. Update delegate rows if their state changed. If that write fails, report the actual outcomes and the stale note to the user.
8. Write the file before proposing learnings. Follow Promote learnings below, then report the handoff path and any fallback used. End here. Continue the task only if the user asks.

```markdown
# Handoff
tool: codex | date: 2026-10-05T14:02Z | branch: feat/x | head: abc1234
worktree: /path/to/checkout | status: active | pr: none

## Goal
## Acceptance
## Done
## In progress

| Delegate | Branch | Worktree | HEAD | Uncommitted changes | Last check and result | Unfinished step |
| --- | --- | --- | --- | --- | --- | --- |

## Next steps
## Open decisions
## Gotchas
## Verify
```

## Promote learnings

1. Propose durable learnings from the session. Skip facts already stated in loaded rules or obvious from the code. If none remain, finish the handoff.
2. Tag each proposal with its scope. These are the default destinations:

   | Tag | Default destination |
   | --- | --- |
   | [project] | `.agnostic-ai/rules/learnings.md` |
   | [personal] | `.agnostic-ai/local/rules/learnings-local.md` |
   | [global] | `~/.agnostic-ai/rules/learnings.md` |

   Resolve project `learnings.md` under the effective `sources.rules` from the project config and any `agnostic-ai.local.yaml` override. Relative paths start at the project root; use absolute paths directly, without expanding `~`. The personal path stays fixed. If `AGNOSTIC_AI_HOME` is nonempty, put global `rules/learnings.md` beneath that directory. Global `sources` config does not change its fixed `rules/` folder. Show the actual resolved destination with each proposal.

   Global scope is available only when the user explicitly picks it for that item.
3. Read each resolved destination if it exists and show one append-only diff per file, naming the actual path before requesting confirmation. Preserve existing entries and frontmatter. For a new file, include YAML frontmatter with `name`, `description`, and `alwaysApply: true` in the diff. Use `name: learnings` for project and global files, and `name: learnings-local` for the personal file so it does not replace the project rule. Global rules are unconditional: omit `scope`, `globs`, and `paths`.
4. Wait for confirmation of each item's content and scope. A handoff request alone does not approve learning writes. Append only approved items; never rewrite existing entries.
5. After project or personal writes, run `agnostic-ai sync` from the project root. After approved global writes, run `agnostic-ai sync --scope user`. If the binary is not on PATH, print the relevant command for the user and mark it pending. Report failed syncs with their error and leave them as unfinished work.
6. After approved writes and sync attempts, gather the selected task's branch, HEAD, and working changes again using the commands above in its recorded worktree. Refresh the handoff header, Done, and Verify with the current git state, learning files changed, and sync results. Record failed or pending syncs separately from completed verification.

## Resume

1. Gather the current branch, HEAD, and `git status --short`. Look for matching manual handoffs in the shared branch store, then the current checkout's branch store, then the old `HANDOFF.md`. Compare `branch:` headers, not filenames. Use the newest matching manual note when several exist. A request naming another branch selects that task rather than treating the selection as a branch mismatch.
2. If no manual note matches but a shared, checkout, or legacy automatic snapshot matches the current branch, use the newest snapshot and continue at step 3. Otherwise, if no note matches, list the task headers from the shared and checkout stores and any legacy note, newest first. Join their branches and recorded `worktree:` paths with `git worktree list --porcelain`. Show branch, date, status, and PR; mark a missing worktree as removed without deleting its handoff. Ask which task to resume. If no handoff exists, tell the user there is no handoff to resume. Listing stays local and makes no network calls.
3. Read the chosen manual note, including any delegate rows under In progress. Find matching snapshots in the shared store (`<branch-slug>.auto.md`), the checkout store, and the legacy `HANDOFF.auto.md`. If the newest snapshot is newer than the manual note, or no manual note exists, read it as additional recent git evidence only when its branch matches the selected task. Keep the manual Goal and Next steps when both files exist. Never let a snapshot from another task replace them.
4. Compare the chosen manual header and recorded changes with the selected task's current Git state, even when a snapshot is newer. Also compare the snapshot header when read. Report the goal, next steps, and any drift, including a changed branch or HEAD. The tool and date identify the earlier session; a tool change is expected when handing off.
5. Ask for confirmation before acting on any unexpected branch, HEAD, or working-tree mismatch. Do not resume until the user confirms. Selecting a matching branch handoff from its own worktree needs no branch mismatch prompt. If a task's worktree is removed, ask where to continue before changing checkouts.
6. Continue from the manual Next steps after comparison and any required confirmation. If only a git snapshot exists without a task goal or Next steps, ask for the user's intended next step before work can continue. Never read or write any tool's own memory store.
