# Decision log

[Contributor docs](README.md)

Design choices and their reasons. Add new decisions without removing earlier ones.

## 001: Go over Phel/PHP

**Date:** 2026-05-03

**Context:** initial language choice. Considered Phel (Lisp on PHP) for faster development and to demonstrate the language.

**Decision:** Go.

**Why:** target users build coding tools across languages (JS, Python, Rust, Go). A PHP runtime cannot be assumed. Go ships a single static binary via Homebrew, `curl | sh`, or `go install`: no separate runtime dependencies, easy builds for other operating systems and processors (`GOOS GOARCH`). Demonstrating Phel did not justify limiting who could run the tool. Tradeoff: give up faster Lisp development to distribute the tool across language communities.

## 002: MD + YAML frontmatter for source format

**Date:** 2026-05-03

**Context:** file format for writing agents, skills, and rules. Considered YAML alone, Markdown alone, and JSON.

**Decision:** MD + YAML frontmatter.

**Why:** matches Claude Code's native format, so migration is copy-paste. Markdown body fits prompts. YAML header fields (frontmatter) are widely understood (Jekyll, Hugo, MDX). Hooks use pure YAML: they have no body, only fields.

## 003: Capability degradation over least-common-denominator

**Date:** 2026-05-03

**Context:** Codex/Gemini/Cursor lack hooks. Skills exist only on Claude. Should the spec omit unsupported features?

**Decision:** support features even when only some tools can use them. Adapters skip unsupported kinds with a warning.

**Why:** restricting specs to features every tool supports would limit Claude users because of other tools' limits. Skipping with a warning makes the gap visible without breaking sync. Future tools may close gaps (e.g. Cursor adding hooks).

## 004: Adapter packages do not import each other

**Date:** 2026-05-03

**Context:** could share more code between adapters (e.g. agent merging logic).

**Decision:** adapters share only via `internal/adapters/internal/emit`. No cross-adapter imports.

**Why:** one tool's special behavior must not affect another adapter. Adding an adapter must not require touching existing ones. Sharing adapter-specific behavior too early has caused problems in similar projects that generate output for different platforms or languages.

## 005: Jev triage for target audits, optional and measured

**Date:** 2026-09-28

**Context:** a daily `/target-audit` sends Sonnet auditors to read every changed vendor page. Most changes are harmless, and reading them all spends the maintainer's Claude or Codex usage window. TypeSafe's Jev returns structured answers (Choice, Noul) for a fraction of a cent. It needs an API key that not every machine or contributor has.

**Decision:** `scripts/jev-triage.sh` asks Jev whether each changed page contradicts any claim we make about its target, and whether it changes a project configuration feature. Jev's possible problems determine the reading order. A target whose changed pages Jev fully answers with no possible problem, a configuration-feature score under 0.1, and no `mentions:` label skips the auditor, and one such target per run is audited anyway. With no key, or on any API failure, the script writes possible problems based on matching words, and every changed page is read as before.

**Why:** On 33 labeled past findings Jev flagged every confirmed difference from vendor documentation in every run, where word matching alone flagged 12 of 18. A full audit of 25 targets with 19 changed pages cost 13 requests, 136,688 input tokens, and $0.0057, checked against the TypeSafe dashboard. The script is optional so audits still work without a key. A wrong `clear` skips a read, so skipping requires a much stricter threshold than requesting review. The random spot check tests that decision. See [Jev triage](jev-triage.md) for measurements.

## 006: Grok Build requires explicit selection

**Date:** 2026-10-23

**Context:** Grok skips ignored project instructions, while sync ignores generated output by default.

**Decision:** Register `grok` as a supported target and offer it in explicit selection, while keeping it outside `DefaultTargets`. Require `gitignore.commit: [grok:instructions]` or an intentionally disabled ignore manager, and check the native rule paths against Grok's root and global ignore inputs before emission.

**Why:** Default generation would otherwise create rule files Grok cannot read. Changing the user's ignore or trust policy silently would hide a real setup decision. This is an explicit exception to the adapter guide's default-target registration step. Setup and runtime limits live on the [Grok Build target page](../site/content/docs/targets/grok.md).

## 007: Caveman source maintenance investigation

**Date:** 2026-10-25

**Status:** Proposed, awaiting maintainer acceptance.

**Recommendation:** Retain the built-in and example pack with their current parity check. They duplicate seven pinned files; current packs cannot replace user-level built-in setup. No user setup or source asset changes.

The [comparison and local proof](experiments/caveman-source-decision.md) record the existing contract, three options, pinning and ownership limits, and migration approval requirements for [#2458](https://github.com/Chemaclass/agnostic-ai/issues/2458).

## 008: Check for a missing user setup on the switch, not on health

**Date:** 2026-11-01

**Context:** A project page needs to know that the user folder is missing before it opens a new tab.

**Decision:** `POST /api/switch` answers 409 with `missing` and the folder path, and starts no server. `/api/health` stays unchanged. A second endpoint, `POST /api/global/create`, exists on project servers only and takes no path.

**Why:** Health loads nothing and runs often; a folder check there adds disk work to every poll. The switch already runs on a click, and it is the one call that would otherwise start a server for an empty folder. A fixed path keeps the create call from writing anywhere else.

## 009: The macOS companion is an app that registers its own login item

**Date:** 2026-11-10

**Context:** macOS lists a bare program's launch agent with a blank terminal icon. It shows an icon and a name only for something that belongs to an app ([#3234](https://github.com/Chemaclass/agnostic-ai/issues/3234)).

**Decision:** On macOS, `companion install` puts the companion in `agnostic-ai companion.app` with the bundle ID `dev.agnostic-ai.companion`, the project icon as a one-image ICNS written in Go, and an ad-hoc signature from `codesign`. Inside an app the window library registers start at login with `SMAppService`, so the item moves to Open at Login. The install removes the bare program and its launch agent and turns start at login on for the app when it was on.

**Why:** A launch agent ties to an app only through a Team ID, which an ad-hoc build has none of. `SMAppService` registers the app itself and works for an ad-hoc app outside `/Applications`. A spike on macOS 27 showed that register and unregister both work, and that a rebuild with a new signature keeps the registration. Writing the icon in Go needs no `iconutil` or `sips` and runs in tests on any system.

## 010: Delete only what agnostic-ai can verify, transcript last

**Date:** 2026-11-11

**Context:** People asked to delete archived chats from the companion for good ([#3275](https://github.com/Chemaclass/agnostic-ai/issues/3275)). Each tool stores a conversation differently, and a delete cannot be undone.

**Decision:** `POST /api/conversations/delete` deletes only local Claude Code sessions in `completed` state. It removes `session-env/<id>`, `file-history/<id>`, `uploads/<id>` and `projects/<project>/<id>/`, each only when the name is exactly the session id, and the transcript `projects/<project>/<id>.jsonl` last. It holds the marks lock throughout, refuses when any of its files was written in or after the archive mark's second, refuses a location that is a link or holds one, and asks the process table again right before it removes anything. Shared files stay: `history.jsonl`, project memory, `tasks/session-<prefix>/` and `telemetry/`. Codex, Cursor, `cursor-agent`, cloud sessions and every session on Windows answer 422 with the reason.

**Why:** Claude Code keeps a session in files named by its full id, so ownership can be checked by name alone. Removing the transcript last means any failure leaves the row listed and archived, and the delete can be retried; the reply is 200 only once the transcript is gone. A file newer than the mark catches a resumed session that wrote only bookkeeping lines, which the list's own time ignores. Cursor keeps every chat in one shared database it holds open, with no delete command. `codex delete --force` removes a thread's row, history and rollout file, but it also deletes a thread a process has loaded, with exit 0 and no warning (tested 2026-11-11 on codex-cli 0.167.1, #3287). The removal is done by Codex, so agnostic-ai cannot check again right before it. On Windows the server cannot see running processes, so "cannot tell" would read as "not running". The process list must be readable before anything is removed, since a failed `ps` reads as "nothing runs". The session is checked again before its transcript, because the side folders can take a while.

**Accepted limits:** A session that starts in the moment between the last check and the removal is not seen. A forked Claude Code session may still point at its parent's saved tool output under `projects/<project>/<parent id>/tool-results/`, and deleting the parent removes it. On one machine 0 of 182 transcripts pointed at another session's folder, so no scan was added. A clock set back after the archive can make a later write look older than the mark, so the delete goes ahead. A resume that recreates an empty side folder, such as `session-env/<id>`, and exits without writing the transcript is not caught, because only file times are compared.

[Decision 012](#012-a-dormant-conversation-is-archived-at-the-moment-of-its-delete) extends the delete to `dormant` rows.

## 011: Model tier descriptions render after the instructions, sorted by name

**Date:** 2026-11-11

**Context:** A model tier's `description` says when to use it, and the main agent needs that text in its instructions ([#3286](https://github.com/Chemaclass/agnostic-ai/issues/3286)).

**Decision:** Sync appends one marked line after each entry point's instructions body, once the per-file view is built, and lists the described tiers sorted by name. `sync --scope user` puts the same line, without markers, in the block it manages. Import drops the marked line.

**Why:** Appending after the view keeps the text out of the `AGNOSTIC_AI.md` layer that `lint` and `explain --file` report, and keeps a `CLAUDE.md` that imports `AGENTS.md` as it is. Config file order is lost once tiers decode into a map; keeping it needs an order-aware decode in three loaders. Sorted order is stable at no cost.

## 012: A dormant conversation is archived at the moment of its delete

**Date:** 2026-11-11

**Context:** The companion shows `dormant` rows under Archived, beside `completed` ones, but only `completed` could be deleted ([#3288](https://github.com/Chemaclass/agnostic-ai/issues/3288)). The oldest chats often hold the most disk space, and the companion has no way to archive a row that already sits under Archived.

**Decision:** A row under Archived can be deleted when it is not running and none of its files was written at or after the moment it was archived. For `completed` that moment is the archive mark. For `dormant` it is the moment the server read the row in the fresh scan of the delete request, in whole seconds. Every other check of decision 010 applies unchanged: a fresh scan, the state read again on the server, the running check before the state, the baseline read before the measure, the process table read again before the removal and before the transcript, links refused, and the transcript last. No new state, mark, field or status code.

**Why:** Confirming the delete is the person's statement that they are done with the chat, as the archive mark is for `completed`. A message written before the server read the row makes the row `unread`, not `dormant`, so the server refuses it as not archived. A file written after the read is at or after the cutoff, so the server refuses it as changed. A later moment, such as when the marks lock is taken, would let a write between the read and that moment through. Two alternatives were rejected. Offering Archive on a dormant row costs a second step on a row already shown as archived, and checks nothing more, since the new mark would also be the moment of the click. Measuring against the last look instead would refuse every later delete when a resumed session wrote only bookkeeping, and the companion has no action to refresh that time.

**Accepted limits:** A dormant session that wrote only bookkeeping lines after the person last looked, and before the server read the row, is deleted. The list's time counts only messages from the person or the agent, so only a message makes the row `unread`.

**Update (2026-11-17, [#3527](https://github.com/Chemaclass/agnostic-ai/issues/3527)):** A terminal session that closed after a reply the person never saw is now `dormant` with `unread`, not `unread`. The delete refuses it with reason `unread` (409) until the reply is read, checked from the marks, whatever the state. Every other check above is unchanged. See [decision 018](#018-a-terminal-session-is-open-only-while-a-process-holds-it). A chat taken back out of the archive that is closed is `dormant` again: right away for a chat the server knows is closed ([#3457](https://github.com/Chemaclass/agnostic-ai/issues/3457)), otherwise once its last write is older than a day. It is still listed under Archived and can be deleted, also from a page loaded before it was taken back. Since #3457, a terminal Claude Code session can be deleted as soon as it closes, not a day later; the process table read again before the removal still refuses one that runs.

**Update (2026-11-18, [#3596](https://github.com/Chemaclass/agnostic-ai/issues/3596)):** An archived row has no read state, so a closed terminal session is `dormant` without `unread`. The delete no longer refuses it as unread, and the reason `unread` is gone. Every other check above is unchanged.

## 013: A conversation names its parent in its own first prompt

**Date:** 2026-11-11

**Context:** `agnostic-ai conversations start` opens a new conversation from inside a running one, and the list shows where it came from ([#3285](https://github.com/Chemaclass/agnostic-ai/issues/3285)).

**Decision:** The new conversation's first prompt starts with the whole line `Continues <tool>:<id>`. The scan reads it as the row's `parent` and cuts it from the title, opening and latest prompt. The brief goes to a one-time file, mode 0600 in a 0700 folder, under a random hex name. The new tab runs a fixed line, `cd '<folder>' && '<agnostic-ai>' conversations run <id>`, and the runner starts the tool with the brief as one argument. The parent is the nearest tool among the command's parent processes: a Claude Code session file whose start time matches, or a Codex process with `CODEX_THREAD_ID` or exactly one thread, or a `cursor-agent` process with `CURSOR_CONVERSATION_ID` or exactly one open chat `store.db`. On `cursor-agent` 2026.11.11-b912975 (tested 2026-11-12, #3327), that variable, the chat folder name and the `agentId` in its `store.db` are the same id, and a first prompt passed as an argument is stored inside `<user_query>`. A Cursor editor chat is refused.

**Why:** Every reader already exposes the first prompt, so the link works across tools with no shared state, and a person can type the line by hand. A link file kept by agnostic-ai would need the new conversation's id, and only Claude Code lets the caller choose it. The fixed line keeps the brief out of every shell and AppleScript string. Variables leak from an outer tool into a tool started inside it, so a tool's variable is trusted only under that tool's process.

**Accepted limits:** The tools' own history shows the link line at the start of a child. A child shows under its parent only when both sit in the same group, so a waiting child stays under Needs you. A child of a parent in another group, or one that is hidden, older than the page, filtered out or deleted, shows as a normal row. A Codex process that holds several threads, without `CODEX_THREAD_ID`, cannot be a parent. Neither can a `cursor-agent` process with several chats open and no `CURSOR_CONVERSATION_ID`.

## 014: A paused companion fades and reads nothing

**Date:** 2026-11-11

**Context:** Hide took the circle off the screen, and only the shortcut or a second `agnostic-ai companion` brought it back. A person who forgot the shortcut could not find it ([#3298](https://github.com/Chemaclass/agnostic-ai/issues/3298)).

**Decision:** Hide becomes **Pause Agnostic AI companion**. The circle stays where it is at 10% opacity, also under the pointer, with no count and no arc. The companion's server stops and nothing polls, as before. A click on the circle, the shortcut or a second start wakes it with a new read. The paused state is not saved, so a restart starts awake.

**Why:** Pause is kept apart from Dim when idle. Dim is a saved setting that fades to 55% while nothing needs you and keeps watching. Pause is the off mode you can still see and click: it costs no reads. "Pause" names a state that lasts until you resume it, and it carries the companion's name so nobody reads it as pausing the agents.

## 015: Hide replaces Pause, comes back dimmed, and Quit asks

**Date:** 2026-11-12

**Context:** Pause (014) left a faint circle on the screen, so it did not get the companion out of the way, and Quit ended the program, so the shortcut no longer brought it back ([#3344](https://github.com/Chemaclass/agnostic-ai/issues/3344)).

**Decision:** The companion has one presence state: shown, hidden or back dimmed. **Hide Agnostic AI companion** takes the circle and the list off the screen; the program keeps running and reading. Its label names the way back: the shortcut's keys, or `agnostic-ai companion` while the shortcut is not active. The shortcut, `agnostic-ai companion` or opening the app again shows the circle where it was, at full color, with the list. While hidden, a conversation that starts waiting brings the circle back at 25% with its count, without the list or the keys; a click or the shortcut brings back full color. The presence is never saved. **Quit** in either menu asks first, in the list, with Quit, Hide instead and Cancel; `stop`, install, upgrade, uninstall and logout never ask.

**Why:** A hidden companion that reads can call the person back when it matters, which 014's problem (a forgotten shortcut) needed. "Starts waiting" compares the waiting conversations of each list with the previous one, by tool and id; the list holds every waiting one of any age. A count alone would miss one conversation that starts waiting while another stops. Two lists are compared only when they could not read the same things (marks, cloud sessions, each tool's store): a list that read more becomes the new baseline instead of news, and a standing note, such as no claude.ai sign-in, still lets a new wait through. Quit asks because it is the only menu entry the shortcut cannot undo.

## 016: A Remote Control session is one row, matched by its bridge id

**Date:** 2026-11-12

**Context:** A local Claude Code session with Remote Control on is also listed among the cloud sessions, so the companion and the web interface showed it twice and counted it twice ([#3362](https://github.com/Chemaclass/agnostic-ai/issues/3362)).

**Decision:** After the scan reads local and cloud rows, a live local session whose `sessions/<pid>.json` holds `bridgeSessionId` `session_<id>` takes in the cloud row `cse_<id>`. The cloud row leaves the list; the local row keeps its state and route and gains `cloud: {id, link}`. The companion marks it **Shared** and offers **Open on claude.ai**, which sends the cloud id to the open endpoint, so the server still opens only links that match the cloud session pattern. The row shows under Local and Cloud. A cloud id that two live sessions claim, a malformed bridge id or a cloud list without that id changes nothing. A seen mark on the cloud id counts for the shared row; its completed and hidden marks and its name stay with the cloud id. Seen, completed, a completion taken back and an open on the shared row are written to both ids in one write; an open of the cloud id writes its seen mark to the local id too. A hide and a name stay on the local id. Only the open request takes the cloud id of a shared row; a mark or rename with it is refused like any id the list does not show.

**Update (2026-11-17, [#3541](https://github.com/Chemaclass/agnostic-ai/issues/3541)):** The server remembers, in memory, each link it saw while the session ran. Once the session ends, the cloud row stays folded into the archived local row, which shows the later of the two last writes. A cloud write more than two minutes after the later of the last cloud write the server saw while the session ran and the local session's last write is new work from the cloud side: the cloud row then shows on its own and counts under Needs you. The two minutes cover the cloud's copy of the last reply: the list is asked only when someone looks, so the last read that saw the session run can be long before its last reply. A cloud write inside them shows on the folded row, unread until seen. This compares a cloud time with a local file time: with the cloud's clock more than two minutes ahead of this computer's, the cloud's copy of the last reply shows the cloud row on its own and counts it twice, as before this change; with it behind, a reply from the cloud side can stay folded up to that gap longer, and while its time is older than the local row's last write it rings no row until the two show apart. A session that says it has no bridge id ends the link; a complete read that no longer lists either row drops it; a failed read keeps it. The marks file keeps, on the cloud id, the last cloud write a shared row showed (`twinShownAt`). A closed row saves a write past the one read while the session ran only once the person saw it, so a reply from the cloud side inside the window is never marked shown while only the borrowed time on the folded row rings it. The accepted cost: the cloud's copy of a last reply that the last live read missed can count once on the cloud row after a restart or a resume without Remote Control. Whenever the cloud row shows on its own, after a server restart, a resume without Remote Control or with a new bridge id, or a delete of the local session, it counts only a later write. The local row keeps its own unread marker for the old reply. An older version that rewrites the marks file drops `twinShownAt`, which brings back the double count for that reply.

**Why:** The ids are the only link the two lists share; a title, folder or time can match two different sessions. The session file is already read for the live check and the cloud list is already in memory, so the match costs one map lookup per row. A seen mark on the duplicate meant the person saw the conversation, so ignoring it would show it unread again. A hide or completion on the duplicate was often made to get rid of the second row, so it must not hide the local one.

**Accepted limits:** The relation between the two ids is undocumented and was measured on one account on 2026-11-12. If it changes, both rows show again, as before this change. Codex and Cursor cloud sessions are not matched. Whether claude.ai moves `last_event_at` when the bridge disconnects is not known: the repository holds no list response captured around a session end. If it does, a terminal closed more than two minutes after its last write shows the cloud row on its own at once, counted under Needs you; and a terminal closed inside those two minutes, after a reply already read, rings the archived row for an event that is no reply, and its delete is refused until Mark as read. Settling it needs two list responses for the same session id: one while a Remote Control session runs, one after it is closed.

## 017: Ghostty types sent text, Terminal pastes it

**Date:** 2026-11-17

**Context:** The companion sends copied text into a chat's input without submitting it ([#3517](https://github.com/Chemaclass/agnostic-ai/issues/3517)). Each terminal app offers a different way in.

**Decision:** Ghostty gets the text through `input text ... to t`. Terminal gets a Cmd+V from System Events, sent only once its tab is selected in the front window. Plain text is pasted only when the clipboard already holds it exactly, so the person's clipboard never changes; only Markdown is put there first. The server types only into a live session that holds its terminal in front, checked right before typing, and removes control characters and bracketed paste markers first.

**Why:** Ghostty's `input text` is a paste: measured on Ghostty 1.4.0, a program that asks for bracketed paste gets every line inside one paste, and the server adds no markers of its own, which would wrap the text twice. Terminal has no such command: `do script` always presses Enter, which would submit the text. A Cmd+V goes to whatever app is in front, so the script checks the front window first and refuses when Terminal did not come forward. It also asks System Events for something harmless before anything else: macOS holds the first event until the person allows it and delivers it even when the script has ended (measured on macOS 27.2.1, [#5440](https://github.com/Chemaclass/agnostic-ai/issues/5440)), so a Cmd+V sent first could paste into another app. Since macOS 27.3 a person allows each app that the companion may control, and macOS drops keys for any other app without an error (measured on 27.3.1, [#5483](https://github.com/Chemaclass/agnostic-ai/issues/5483)). Reading that app's windows needs the same permission and does fail, so the script reads Terminal's windows after the paste, and a refusal means that the text did not arrive. The read comes after the key press because only the key press makes macOS ask.

**Accepted limits:** Pasting into Terminal needs macOS Accessibility access. A program that does not ask for bracketed paste reads each newline as Enter in both apps; Claude Code and Codex ask for it. cursor-agent is never typed into: it was not checked, and it does not say when it waits for an answer. macOS may refuse to bring Terminal forward, and the send then says to paste by hand.

## 018: A terminal session is open only while a process holds it

**Date:** 2026-11-17

**Context:** Needs you, Working and Active should list only sessions the person can still use ([#3527](https://github.com/Chemaclass/agnostic-ai/issues/3527)). A terminal session that ended with an unread reply stayed under Needs you. Desktop, chat, Cowork and cloud conversations went under Archived after a quiet day, though they stay open in their app.

**Decision:** With a full process read, a terminal session (`app` `cli`: Claude Code, Codex and `cursor-agent`) is `blocked`, `working`, `unread` or `active` only while a process holds it. Once none holds it, it is `dormant`, or `completed` when the person archived it, and `unread: true` marks a reply not seen. It leaves `needsYou`, and a delete is refused until the reply is read. A scan that reads a closed session with an unseen reply saves that write's time as `closedWrittenAt` in its marks entry, without marking it seen. Once a process holds the session again, a write up to that time needs nobody; a later write is `unread` or `blocked` again. The resumed row keeps `unread: true`, `active` and not counted, until the person reads it, so one rule holds whether it runs or closes again. A failed read ignores `closedWrittenAt` and goes by the seen mark. The first page always holds a row with `unread`. A Claude Code session that began in the desktop app or an editor follows that app's rule once no terminal holds it. One last used in an editor or the desktop app keeps that app, since only a terminal writes `sessions/<pid>.json`. An unreadable `sessions/<pid>.json` blocks closure only while the process its name gives runs. On Linux, process file handles for Codex locks and `cursor-agent` stores come from `/proc` when available. The `lsof` path checks each store with one `lsof +D` run ([benchmark](benchmarks.md#which-process-holds-a-thread)). Desktop, chat, Cowork and cloud conversations are never archived by age: only an archive here or in their app archives them. A cloud status older than a day still stops counting as work, and the row falls back to `active` or `unread`. Editor panels (`ide`) and background jobs keep the one-day fallback. A live session that no tab shows gets its resume command with a note to end that process first. A closed terminal session's route says Resume. Archiving stays local: nothing is written to another app.

**Why:** A process that holds the session is the only signal every terminal tool gives, and the scan already reads it. An exit hook or a transcript write is not sent on a crash, a kill or a reboot. Archiving a closed unread session keeps Needs you for sessions the person can act on, and the marker keeps the reply in view. Saving the closed write, not a seen mark, keeps the reply unread on the archived row and still lets a later reply count after a resume. Quitting a desktop app closes none of its chats, so their age said nothing. An editor's selected tab and an attach terminal are no reliable signal for editor panels and background jobs. Starting a second copy of a running session would compete with it, so the server only offers the command.

**Accepted limits:** A process that ends shows within a minute, the bound the scan already keeps for a list that did not change. A failed or unavailable process read or an unreadable session file keeps the old cutoff. So does an unreadable or linked Codex lock or `cursor-agent` store. The `lsof +D` path checks each requested file with `lstat` and each folder with an open, since `lsof +D` silently skips unreadable folders and links. Process ids are read on this computer only: a store shared with a container, WSL or another account can name a process that runs elsewhere, and the server does not detect another process namespace. A session closed and resumed between two reads shows its old reply as new, since the scan saw no closure; handling that needs a resume time each tool does not give. A Remote Control session that ends keeps its cloud twin folded in while the server that saw them shared runs, as decision 016 says. After a server restart the twin shows again as its own row; it does not count a reply the local row already showed, except the unread last reply whose cloud copy came after the last live read, which counts once there (decision 016), and marks made after the restart no longer pass between the two rows. The `/clear`, in-process `/resume` and fork cases are tested on the scanner side only: they assume Claude Code points `sessions/<pid>.json` at the new id, which was not checked against Claude Code. A fork copies the old reply under a new id, so that reply can show under Needs you once more on the fork: what a real fork transcript looks like could not be confirmed, so nothing links the fork to its parent. A seen mark keeps whole seconds; every reader also writes whole seconds, so a mark in the reply's second covers it. The marks of a conversation deleted in its app are pruned as [decision 019](#019-a-mark-goes-after-30-days-of-full-reads-that-miss-its-conversation) says.

**Update (2026-11-18, [#3596](https://github.com/Chemaclass/agnostic-ai/issues/3596)):** Archived means archived: an archived row has no read or unread state. A closed terminal session with an unseen reply is `dormant` without `unread`, can be deleted without being read, and is no longer pinned to the first page. `closedWrittenAt` is still saved, so a session resumed by hand is `active` with `unread: true` until read, as above. A claude.ai reply that stays folded into a closed shared row is therefore not flagged until the cloud row shows on its own.

**Update (2026-11-24, [#3986](https://github.com/Chemaclass/agnostic-ai/issues/3986)):** A failed process read also honors `closedWrittenAt` when deciding whether a reply needs attention. The saved write time provides no evidence about which process holds the session now. Later writes use the usual fallback until a process read succeeds.

## 019: A mark goes after 30 days of full reads that miss its conversation

**Date:** 2026-11-17

**Context:** A conversation deleted in its app kept its entry in `conversation-marks.json` for good ([#3540](https://github.com/Chemaclass/agnostic-ai/issues/3540)). Only a read that lists every conversation a store holds can show one is gone. A read that failed, was canceled, stopped at a page or kept only a time window shows nothing. The marks file is shared by every server of the user, while each server reads the stores its own `CLAUDE_CONFIG_DIR` and `CODEX_HOME` name: the companion, started at login, sees neither variable of a shell.

**Decision:** Each reader says whether its read was complete, and then gives every id its store holds, whatever the folder filter of the scan, with where that conversation's own data sits. Three stores can: Claude Code transcripts, Codex threads and `cursor-agent` chats. The Claude Code and `cursor-agent` folders are listed with a check on each folder, since a glob skips one it cannot open without an error. A `cursor-agent` chat store whose metadata cannot be read makes the read incomplete, and so does a read that lists no conversation at all, since an empty folder can be a store that moved or a disk not mounted. The Claude app's cached sidebar, the ChatGPT catalog, Cursor's editor chat index and the cloud lists cannot. A mark records `source`, `store` (a short hash of the store's folder, absolute with links followed) and `file` (its transcript, rollout or chat folder: relative to the store, or a full path for a Codex rollout outside `CODEX_HOME`) from the complete read that listed it: when it is made, from the last read, or else at the next complete read. The file's top-level `stores` keeps each such folder by its hash. Only complete reads of that same store age it. When the recorded folder is gone and a complete read of another store lists the conversation, the mark takes that store and file. Two stores that both exist and list it keep the first, so two servers do not move it back and forth. The first complete miss sets `missingSince` and `lastMissAt`. When one missing mark of a store is due a save, a day after its `lastMissAt`, every missing mark of that store is saved in the same write. A miss more than 8 days after `lastMissAt` (7 days plus the day a save can lag), or an unreadable time, starts both again. A complete read that lists it clears both. Once `missingSince` is 30 days old, the scan checks with one `lstat` that `file` is gone, then drops the entry and the in-memory app archive it had. If `file` is still there, or not known, the mark stays, and in the first case the 30 days start again. A mark no complete read ever listed is never dropped. The pass runs inside the scan's hold on the marks lock and writes only when something changed.

**Why:** A missing transcript, thread row or chat store is a strong sign of deletion only when the whole store was read, and a complete read can still be wrong: Codex's `threads` table indexes the rollout files, and a new `state_<n>.sqlite` can start empty or part filled after an update. The check on the conversation's own file at the moment of deletion catches that, and costs one call per mark only then. Tying a mark to one store keeps a server that reads another store from aging it, and from rewriting the file on every scan. The gap rule keeps the 30 days a span of reads, so a computer off for a month removes nothing on its first read back. Saving the missing marks of a store together keeps the writes to one a day per store, whatever time of day each went missing. The file now keeps fields it does not know, so a newer version's fields survive this one's writes. A file with none is read in one strict pass, about a quarter slower than before ([benchmark](benchmarks.md#reading-and-pruning-the-marks)).

**Accepted limits:** Thirty days and seven days are choices, not measures. A server that reads a store less often than every 8 days never prunes it. A conversation whose store moved and that is gone from the new store too keeps its mark for good, and so does one whose old store folder still exists but that no server reads any more. Folder names that differ only in letter case name different stores. Whether a store's folder exists is judged at the read, so a folder on a volume that is not mounted reads as gone: when another store holds a copy of the same conversation, its mark moves there and does not move back. A store that is missing reads as incomplete, so a tool removed from this computer keeps its marks. Cursor's editor index filters subagent chats and unnamed ones, and what Cursor does with a deleted chat there was not checked, so its marks stay. So do marks from before this version whose conversation is already gone, and the marks of a chat already missing when an older version rewrote the file: that version drops `source`, `store` and `file`, and the chat can never be listed again to restore them. A Codex thread whose index row names no rollout keeps its mark. A broken link or unreadable folder under a store keeps every mark of that store until it is fixed. A chat that returns after its mark went, from a backup or a sync, loses its name and its completed and hidden marks, and shows unread. Remembered tabs already expire on their own after 30 days.

## 020: No safe key route selects a Claude Code subagent

**Date:** 2026-11-19

**Context:** Clicking a Claude Code subagent row in the companion only brings its parent's terminal tab to the front ([#3667](https://github.com/Chemaclass/agnostic-ai/issues/3667)). Sending keys could also switch the terminal to that subagent's transcript. Step 5 of the issue may do that only along a route this probe proves safe. Measured on Claude Code 2.1.328 with Haiku, driven by script in tmux 200 columns wide: one session in the fullscreen renderer (`CLAUDE_CODE_NO_FLICKER=1`, auto mode) with three background subagents and one nested one, and one in the classic renderer (`--settings '{"env":{"CLAUDE_CODE_NO_FLICKER":"0"}}'`, manual mode) with two background subagents.

**Decision:** No safe route. The server sends no keys to select a subagent. The open reply names the subagent and says how to reach it by hand: press Down until a row below the prompt is selected, move to the subagent with Up and Down, and press Enter; to go back, select `main` the same way and press Enter.

**Findings:**

- Rows. Below the prompt, `main` is always the first row, then one row per running top-level subagent, in spawn order. A row shows the agent type (or the teammate name), what it waits on, and its description. A subagent that finished leaves the list. A nested subagent is folded into its parent's row as `(+1)` and gets its own row, under a tree line, only while its parent's or its own transcript is shown. In a nested subagent's view, the list holds only `main`, its parents and itself, so the same position names a different agent in each view.
- Files. `subagents/agent-<id>.jsonl` names carry a random id (`agent-a<name>-<id>` for a named teammate), so their sort order is not the spawn order; in the fullscreen run the three top-level files were created in the same second. The spawn order is the order of the `Agent` calls in the parent transcript; `toolUseId`, `spawnDepth` and `parentAgentId` in `agent-<id>.meta.json` link each file to its call and parent. A meta file says `"finished": true` while its agent still shows as a row waiting on its own background shell.
- Keys into the rows. Down or Ctrl+N from the prompt. The number of presses depends on what the screen holds: one press reaches `main` when no background shell or monitor runs, two when one does (the first selects the footer's tasks item, where Enter opens the tasks dialog). A one-line draft needs the same count as an empty prompt. In a draft of several lines, or while browsing prompt history, each press first moves through the lines or the history. With a draft that starts with `/`, Down moves through the command menu, so a following Enter runs a command such as `/clear`. Down stops at the last row and does not wrap. Up from `main` goes back to the footer item and then the prompt.
- While the main agent works, the same keys behave the same. While a permission prompt is open (seen in the classic renderer, manual mode), the rows are hidden and Down moves the answer: two Downs and Enter answer "Yes, and switch to auto mode". The row keys, Enter and `x` behaved the same in both renderers; the nested rows and Escape were seen in the fullscreen one only.
- Stop keys. `x` on a selected row stops that subagent at once, with no question, and selection jumps to `main`. Ctrl+X Ctrl+K stops all agents. In a subagent's view, Escape with the prompt focused stops the subagent shown (the footer says "esc to stop"); from the rows, the first Escape only moves focus to the prompt. Left on an empty prompt asks to send the whole session to the background, where Enter confirms.
- Typed text. While a subagent's transcript is shown, the prompt reads "Message @<agent type>…" and its border shows the description. A message sent there goes to that subagent and wakes it. The draft is shared: text typed in a subagent's view is still in the prompt after going back to `main`, and Enter then sends it to `main`.
- `/tasks` lists background shells and monitors, teammates, and an "Earlier in this session" group of finished subagents. A running subagent that is not a teammate shows there only through a shell or monitor it started; one with neither is reachable only from the rows. Typing does not filter the list, and `x` there stops the selected shell. This differs from the subagents docs page, which says `/tasks` lists running subagents and Enter on one opens its transcript. What Enter does on a teammate row, and whether the order stays stable as tasks start and end, was not measured.
- Routes by id or name: none found. `claude --help` has no such flag; `--agent` picks the agent for the whole session. `claude attach <id>` with a subagent id answers "No session matching". `claude agents --json` lists sessions, not subagents. No file route is documented, and writing into the session folder was not tried. The keybindings name `footer:*` actions that move by position only. Hooks and the `subagentStatusLine` setting run commands whose documented output reports status; none of it changes the view. Remote Control documents no such action.

**Why:** The server sees neither the draft nor which view is shown. The count of Downs that reaches a row changes with a running shell, a draft of several lines and history browsing, and a draft that starts with `/` turns the final Enter into a command. The guards Step 5 planned (a waiting session, an unknown state, a process that does not hold the terminal, a tab that is not in front) catch the permission prompt but none of these. A Down or Enter that lands in the wrong place answers a prompt, opens the tasks dialog or runs a command. A route back to `main` cannot use Escape either: in a subagent's view, an Escape too many stops that subagent. A route that pressed Down until it stops at the last row and then counted Up would be safe only on a known empty prompt in the `main` view, and neither is visible from outside.

**macOS permissions:** Ghostty 1.4.0's scripting dictionary has `send key "<name>" to <terminal>` with modifiers, aimed at one terminal under the Automation consent that `input text` already uses (017); the launcher already sends `send key "enter"` to a new tab's shell. Terminal has no command for one key: `do script` presses Enter after its text (017), and an arrow key needs System Events `key code`, which needs Accessibility for the app that runs the script and reaches whatever app is in front. iTerm2 3.6's dictionary offers `write text`, which could carry an arrow key's escape code under Automation only; the launcher does not drive iTerm2, and this was not tried. Entry 024 later made the launcher drive iTerm2.

**Accepted limits:** Which permission dialog each terminal app shows, and whether it names the companion or the terminal that runs `agnostic-ai serve`, cannot be checked by script; that needs a hand check on macOS (the open checks in [#3601](https://github.com/Chemaclass/agnostic-ai/issues/3601)). Not checked in this probe: whether Claude Code reads Ghostty's `send key` arrow keys and Enter as typed ones; the behavior in Terminal, iTerm2, Ghostty and other apps outside tmux; user keybindings that move these actions; and the default keys of `chat:attentionUp` and `chat:attentionDown`, which appear in the binary and may jump between agents. The probe ran once per renderer on one account.

**Revisit when:** Claude Code adds a way to select a subagent by id or name (a command argument, a keybinding action, a Remote Control call), or a way to read the draft and the shown view.

## 021: A cloud handoff launches Claude Code through a terminal and Codex with an environment id

**Date:** 2026-11-19

**Context:** The `cloud-handoff` skill ([#3666](https://github.com/Chemaclass/agnostic-ai/issues/3666)) needs the exact launch lines and failure texts of `claude --cloud` and `codex cloud exec` before any skill text is written. Measured with Claude Code 2.1.328 and Codex 0.170.0 on macOS, on one account each, from a Claude Code session's shell tool. Claude Code got one real launch from a pushed throwaway branch. The Codex account has no cloud environment, so Codex got no launch. Each cell says where its fact comes from: measured, from source (Claude Code's bundled CLI code, or Codex's released source at tag `rust-v0.170.0`, `codex-rs/cloud-tasks/src/lib.rs`), or from the vendor documentation.

**Decision:** The skill uses these lines and expects these results.

| | Claude Code | Codex |
|---|---|---|
| Launch | `claude --cloud "<prompt>"`, with a terminal on standard output | `codex cloud exec --env <id> --branch <branch> "<prompt>"`, or `-` as the prompt to read it from standard input |
| From an agent's shell tool | Measured: refused, exit 1, `Error: --cloud requires an interactive terminal.` then `Non-interactive runs (piped stdout, --init-only, --sdk-url) run locally and would silently ignore --cloud. Drop --cloud, or run in an interactive terminal.` The same shell tool launched it when it gave the command a pseudo-terminal (a Python `pty.fork` helper). `script` was not measured. | Measured for the error paths only: they ran without a terminal and reached the cloud. Source: `exec` opens no terminal interface. A launch was not measured. |
| With `-p` | Measured: refused, exit 1, `Error: --cloud cannot be combined with --print.` then ``Starting a new cloud session with --cloud is interactive only: drop --print, or drop --cloud to run locally. To message an existing cloud session instead, pass its ID: `claude -p "message" --cloud <session-id>` (find IDs at claude.ai/code).`` | Not applicable |
| Prints | Measured: three lines, then it restores the terminal's modes but keeps running: `Created cloud session: <title>`, `View: https://claude.ai/code/session_<id>?from=cli&m=0`, `Resume with: claude --teleport session_<id>`. It did not exit within 90 seconds and was killed, so a wrapper must read those lines and then kill the process. | Source: one line on success, the task URL `https://chatgpt.com/codex/tasks/<task_id>`, exit 0; non-zero when submission fails. |
| Branch | Documentation: clones the GitHub remote at the current branch, so push first. If the branch is not on GitHub, it prints a line starting `Branch <name> is not on GitHub` and starts from a pushed commit or the default branch. Measured: the session works on a new branch of its own, `claude/<slug>` (here `claude/probe-only-1f5s8s`), pushed only when it has changes. The handed-off branch is only its starting point. | Source: `--branch`, else the current branch, else the default branch, else `main`. The repository is the one the environment names, not the local remote. Nothing checks that the branch is pushed. |
| No Git remote | Documentation, not run (a run would have created a second session): no error; it uploads a bundle of the local repository, uncommitted changes to tracked files included, except `.env` and key files on macOS and Linux. Needs at least one commit, under 100 MB, git 2.31 or later. | Measured: no effect, the launch depends only on the environment (`Error: no cloud environments are available for this workspace` here, the same as from a checkout with a remote). |
| Repository not connected | Measured on Linux on 2026-12-23: without the Claude GitHub App it asks `Upload this repository to Anthropic?`. After a yes, the session holds the pushed files in one new commit, `seed`, on `master`, with no remote. It cannot push. | Not measured: an environment names its repository when it is created. |
| Not signed in | Measured with an empty configuration folder: ``Error: Cloud sessions need a claude.ai sign-in. Run `claude auth login` (or /login in a local session), then try again.`` The terminal interface stays open. | Measured with an empty `CODEX_HOME`: exit 1, `Not signed in. Please run 'codex login' to sign in with ChatGPT, then re-run 'codex cloud'.` |
| Environment id | Not needed. `--environment <id>` only targets a self-hosted environment (`ccpool_...`). | Measured: no `--env`, exit 2, `error: the following required arguments were not provided:` then `--env <ENV_ID>`. No environments at all, exit 1, `Error: no cloud environments are available for this workspace`. Blank, exit 1, `Error: environment id must not be empty`. Source: a wrong id gives ``environment '<id>' not found; run `codex cloud` to list available environments``, and `--env` also accepts an environment's label, matched without case. |
| Title | Measured: `Probe only`, for a prompt starting `Probe only. Reply with the word ok.` Source: claude.ai generates the title and the branch name from the prompt; without a generated title the CLI uses the prompt's first 75 characters. The prompt's first line is not the title as is. | Not measured. |
| Id and bring-back | Measured: `claude --teleport session_<id>` found the session, loaded its conversation and named its branch, then reported `Couldn't check out branch 'claude/probe-only-1f5s8s'` because the session pushed nothing, and resumed without it. Source: `cse_<id>` is accepted too. The companion lists the session as `cse_<id>`, with the same suffix. | Source: `codex cloud status`, `diff` and `apply` take the id or the whole task URL; the CLI keeps the last path segment. `status` exits 1 whenever the task is not ready, so non-zero does not mean a bad id. Measured: an unknown id fails with `get_task_details failed: ... 404 Not Found; ... {"detail":"Invalid task ID"}`. |
| Prompt length | Not found in the CLI; the longest prompt the server accepts was not measured. | Source: no limit in the CLI; an empty prompt on standard input fails with `no query provided via stdin (received empty input).` The server limit was not measured. |
| Companion | Measured: `agnostic-ai serve --global --cloud-sessions` listed it 21 seconds after launch (polled every 10 seconds; absent at 10 seconds) as `app: cloud`, title `Probe only`, state `unread` once the reply came, opening `https://claude.ai/code/session_<id>`. | Not measured. |

**How a user finds the Codex environment id:** environments are created and listed at [chatgpt.com/codex/settings/environments](https://chatgpt.com/codex/settings/environments). `codex cloud` with no subcommand opens a picker that browses them, and `codex cloud list --json` shows `environment_id` and `environment_label` for each past task. No CLI command lists the environments themselves, and none creates one.

**Follow-up, 2026-11-25:** Claude Code documents a [local upload when the GitHub App is absent](https://code.claude.com/docs/en/claude-code-on-the-web#send-local-repositories-without-github). This path can include uncommitted changes and branch history. Launch Claude Code from a clean temporary clone of the exact pushed commit with one commit, one branch and no tags. The sample-repository test exercises the clone and the launch wrapper with a stand-in for Claude Code. The live bundle upload is still open in [#3666](https://github.com/Chemaclass/agnostic-ai/issues/3666).

Claude Code 2.1.332 reached the sign-in refusal through the `script` wrapper on macOS 27.2.1 with a signed-out sample profile. Codex 0.171.0 reported no cloud environments for this workspace in `cloud list` and the picker. The signed-in Linux wrapper and configured Codex runs still need live verification.

**Follow-up, 2026-11-30:** On Debian 13.8 arm64, the shipped Linux wrapper ran Claude Code 2.1.332 with `script` from util-linux 2.41.5. The disposable container had networking disabled, an empty credential store, a profile that had completed onboarding and a read-only checkout with one synthetic commit. The wrapper printed “Cloud sessions need a claude.ai sign-in” and suggested `claude auth login` or `/login`. It returned no session link. After the test stopped the wrapper and its input `sleep` process, the Claude cloud child had exited.

Separately, a filtered cloud task listing with Codex 0.172.0 reported no cloud environments for this workspace. A signed-in Linux launch still needs to verify the prompt received by the remote session and that its link opens. [Probe results in #3666](https://github.com/Chemaclass/agnostic-ai/issues/3666#issuecomment-7289261457)

**Why:** The skill runs inside an agent's shell tool, which has no terminal, so Claude Code needs a pseudo-terminal wrapper with a time limit, or the user runs the printed line in their own terminal. Both tools start from what the remote holds on the named branch, so the skill pushes first, and with no remote it stops: Claude Code would upload a bundle instead, but then the work exists only on this computer and in the cloud session. The cloud session commits to its own `claude/<slug>` branch (Claude Code), so the skill tells the user that the cloud work arrives on a new branch, brought back with `claude --teleport <id>` or `codex cloud apply <id>`, and that the handed-off branch stays theirs. The title is generated by the cloud, so the skill cannot rely on its first line becoming the row title.

**Accepted limits:** One Claude Code launch on one account, made through a pseudo-terminal from an agent's shell; no launch was typed in a plain user terminal, since an agent has no terminal of its own and the skill will run in the same pseudo-terminal setup that was measured. The exit code after a successful Claude Code launch is unknown, since the process stayed open after printing. The Claude Code no-remote case comes from its documentation, as did the not-connected case until it was measured on 2026-12-23, since running them would create more sessions. Neither tool's server prompt limit was measured, since finding it means sending ever longer prompts, each one a new cloud session. The Codex launch, its title, its branch handling on the server and its companion row were not measured: the account has no cloud environment, and creating one was out of scope. The Claude Code session was left on claude.ai: the CLI has no command to stop or archive it. Cloud launches for other tools were not checked.

**Follow-up, 2026-12-11:** Codex 0.175.0 removed `codex cloud` and `codex apply`. The 0.177.1 `codex exec --cloud --env` path selects an environment and starts its thread with the default revision selection. The skill checks for legacy branch selection before any Git changes and otherwise offers a local handoff. The branch and return path still need an account-backed check where the legacy commands are available. [Codex 0.175.0 release notes](https://github.com/openai/codex/releases/tag/rust-v0.175.0) · [Codex 0.177.1 thread start](https://github.com/openai/codex/blob/rust-v0.177.1/codex-rs/exec/src/remote.rs#L255-L272) · [#3666](https://github.com/Chemaclass/agnostic-ai/issues/3666) · [#5171](https://github.com/Chemaclass/agnostic-ai/issues/5171).

**Follow-up, 2026-12-23:** Claude Code 2.1.357 asks "Trust this folder?" in each new temporary clone, so the launch from an agent's shell never returned a link. The wrapper now stops at that question, at the upload question and at the first-start screen, keeps the clone, and prints one command for the user's own terminal. The skill does not set `hasTrustDialogAccepted` for the clone, because that answers a security question for the user. Launching from one fixed folder would make one answer last, but it would also keep the upload answer for later content: Claude Code saves both answers for the exact folder, as `hasTrustDialogAccepted` and `hasAgreedToCloudUpload`. The printed command carries `CLAUDE_CONFIG_DIR`, so the session starts in the same account. [#5401](https://github.com/Chemaclass/agnostic-ai/issues/5401)

**Follow-up, 2026-12-23, live Linux runs:** Claude Code 2.1.357, the published agnostic-ai 0.106.0, `script` from util-linux 2.41.5 and Debian 13.8 arm64 in a virtual machine, with private synthetic repositories. As shipped in 0.106.0, all three runs stopped at the trust question. With that folder trusted by hand:

- **Signed in, with the GitHub App:** the `script -q -c` wrapper, started from an agent's shell, returned the session link and left no process. The prompt arrived whole. The session started from the pushed branch and commit, and pushed its work to its own `claude/...` branch.
- **Signed in, without the GitHub App:** the upload question came next, and was answered by hand. The upload held only the pushed files: no untracked file, no local-only branch, no earlier commit. The session committed its work but could not push it, and `claude --teleport` brought back the conversation without the commit. The skill's prompt and reply did not cover this case. [#5402](https://github.com/Chemaclass/agnostic-ai/issues/5402)
- **Signed out:** Claude Code printed the sign-in message, and the skill gave the remedy and no link.

These runs came before the wrapper that stops at the questions. Not measured: its printed command in a signed-in terminal, and a signed-in launch on macOS with this version. [Run results in #4452](https://github.com/Chemaclass/agnostic-ai/issues/4452#issuecomment-8000004318)

**Follow-up, 2026-12-23, sessions started from an upload:** The agent cannot know before the launch whether the session starts from GitHub. Every Claude Code prompt therefore tells a session without an `origin` remote not to push and to return its full diff. The trust question comes first and stops the agent, so the user meets the upload question alone. That is why the agent explains it in the reply to the first question. Measured with Claude Code 2.1.357 on Debian 13.8 arm64, with a synthetic repository whose `origin` is a folder on the same machine:

- **Printed command:** run unchanged in a signed-in terminal, it asked the trust question, then the upload question.
- **Upload answered No:** nothing was uploaded and no session started. The folder and the trust answer stayed, so the same command could run again.
- **Upload answered Yes:** the session did not push, and its final message held the full diff. That diff applied to the pushed branch, and the test in it passed.

Not measured: a session that commits before it writes the diff, this run from a GitHub repository without the app, and the same command starting from GitHub once the app has access. [#5402](https://github.com/Chemaclass/agnostic-ai/issues/5402)

## 022: In Claude Code a permission hook's allow skips ask rules, and the prompt shows while the hook runs

**Date:** 2026-11-19

**Context:** Approval modes ([#3700](https://github.com/Chemaclass/agnostic-ai/issues/3700)) answer a permission prompt from a `PermissionRequest` hook. The plan rests on vendor docs; this probe runs the hook in real sessions. Measured on Claude Code 2.1.328 with Haiku and Codex 0.170.0 with its default model, on macOS, driven by script in tmux 200 columns wide. Each tool ran in a scratch project with one hand-written hook, a shell script that logged its input and answered by a mode read from a file. Claude Code read only project settings (`--setting-sources project,local`, manual mode, fullscreen renderer: `CLAUDE_CODE_NO_FLICKER=1` came from the shell environment), with the hook in the project's `.claude/settings.json` and `timeout: 5`. Codex used a temporary `CODEX_HOME` holding the hook in its `hooks.json` (the user-level location) with `timeout: 5`, and `approval_policy = "on-request"` and `sandbox_mode = "read-only"`, so every write asked. Claude Code ran as one session; Codex ran as four, one per configuration. Triggers were `touch` and `echo` in the scratch project. Times below start when the message was sent, with the screen polled every 0.25 s unless a row says otherwise.

**Decision:** Slice 3 keeps the reply `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}` for both tools and keeps "print nothing, exit 0" as the way to leave the prompt. Three findings change the plan. First, in Claude Code an allow from the hook skips the user's `ask` rules, so the hook must also ask when the request matches one. That conflicts with slice 2's rule that the gate is a pure function with no I/O: slice 3's `hook approve` must read the `ask` lists from the settings files Claude Code reads (user, project, local, managed) and hand them to the gate as extra always-ask patterns. Rules passed with `--settings` on the command line cannot be read; the docs must say so. Second, a hook `allow` does not stop Claude Code from recording a wait: it draws its prompt and writes `"status": "waiting"`, `"waitingFor": "permission prompt"` to `~/.claude/sessions/<pid>.json`, the file the companion reads, for as long as the hook runs. Slice 4 must not count a Claude Code wait as "Needs permission" while the approvals hook may still answer it, for example by ignoring a `permission prompt` wait younger than the hook timeout when the mode is not `ask`, or by matching it against the decision log. Third, a hook `deny` blocks the call in both tools and shows no prompt, unlike the plan's rule that a denied request falls back to the tool's prompt; the planned hook never denies, so only the plan text changes.

**Findings:**

| Question | Claude Code | Codex |
|---|---|---|
| Hook replies `allow` | No prompt. The call ran and the transcript line read `Allowed by PermissionRequest hook`. | No prompt. The call ran. |
| Hook prints nothing, exit 0 | The prompt shows. | The prompt shows. |
| Hook exits 2 with text on standard error | The prompt shows. | The call is blocked: `Blocked by hook`, then the error text, and the agent is told it was rejected. Same as a `deny` reply. |
| Hook prints text that is not JSON | The prompt shows. | The prompt shows. |
| Hook replies `deny` with a message | Blocked: `Denied by PermissionRequest hook`, and the agent reads the message. | Blocked: `Blocked by hook`, and the agent reads the message. |
| Hook runs past its timeout (5 s, script sleeps 30 s) | The prompt was already on screen 1.1 s after the request, while the hook ran. The hook was cancelled at 5 s; the prompt stayed. | Nothing shows until the timeout. The prompt appeared 7.7 s after the request, under `Hook failed`, `hook timed out after 5s`. |
| Session status file the companion reads (`~/.claude/sessions/<pid>.json`, polled every 10 ms) | With a fast `allow` (four runs), `waiting` / `permission prompt` for 20 to 220 ms, then back to `busy`. With an `allow` after 3 s, `waiting` for 3.07 s. With the hook silent, `waiting` until answered. | Not applicable: the companion reads a Codex local wait from a rollout that has not changed for 5 minutes (`codexQuietSpan`, `internal/conversations/codex.go`), so a hook decision that takes seconds never shows as a wait. Not measured. |
| When the prompt is drawn | While the hook runs. A hook that answered `allow` after 3 s left the prompt on screen for 3 s, then it closed and the call ran. A hook that answered in 36 ms still showed the prompt for one 40 ms screen capture. | After the hook ends. A hook `allow` showed no prompt in 400 captures over 16 s. |
| A user `ask` rule matches, then the hook replies `allow` | The call ran with no prompt (one project rule, `Bash(echo askrule*)`, in manual and accept-edits mode). With the hook silent, the prompt named the rule: `Rule Bash(echo askrule*) from shared project settings says to ask.` An `echo` that matched no rule ran with no hook call. | Not tried: Codex `ask` rules were not set up. |
| A user `deny` rule matches | The hook was not called; the call was refused by the rule. | Not tried. |
| One approval covers one call | Yes. After an `allow`, the next `touch` reached the hook again. | Yes, same check. |
| `permission_mode` in the input | `default` in manual mode, `acceptEdits`, `plan`, `auto`. In auto mode the hook ran for an `ask` rule, whose prompt said `overrides auto mode`. | `default` in every run, with and without the reviewer. |
| Other prompts that reach the hook | `AskUserQuestion` and `ExitPlanMode` (plan mode), each with its own `tool_name`. | Not seen. |
| Input fields | `session_id`, `transcript_path`, `cwd`, `scratchpad_dir`, `prompt_id`, `permission_mode`, `effort`, `hook_event_name`, `tool_name`, `tool_input`, and `permission_suggestions` on some prompts. `Bash` input: `command`, `description`. `Write` input: `file_path`, `content`. | `session_id`, `turn_id`, `transcript_path`, `cwd`, `hook_event_name`, `model`, `permission_mode`, `tool_name`, `tool_input`. `Bash` input: `command`, `description` (the approval reason). An edit arrives as `tool_name: "apply_patch"` with the patch text in `command`. |
| Hook trust | No step. A project hook ran once the folder was trusted. | A new or changed hook stops startup with `Hooks need review`. "Continue without trusting" left the hook unrun and the prompt showed. Trust is saved in `CODEX_HOME/config.toml` under `[hooks.state."<hooks.json path>:permission_request:0:0"]` as `trusted_hash`. |

Codex with `approvals_reviewer = "auto_review"` (set with `-c`):

- The hook runs first, right after the tool call and before the reviewer.
- Hook silent: the reviewer decided, with no prompt. The command tool's own `Wall time` in the rollout, which covers approval and run, read 3.2 s.
- Hook `allow`: the same `Wall time` read 0.1 s. No sign of a reviewer call, so the hook's allow wins and the reviewer is skipped.
- Hook `deny`: the call was blocked with the hook's message.
- The input does not say which reviewer is active: `permission_mode` stayed `default`. The hook has to read the policy on its own.
- A project's `.codex/config.toml` with `approvals_reviewer = "auto_review"` was honored in a trusted project: the thread settings in the rollout recorded `auto_review` and a write ran with no prompt and a silent hook.

**Why:** Claude Code's precedence rule for `ask` rules is documented for `PreToolUse` only, and the run shows it does not hold for `PermissionRequest`. A user who wrote `ask` for a command in their settings would lose that prompt under `yolo` unless the hook reads those rules. The input carries no field that says a rule caused the prompt: in this run the `ask` rule prompts came without `permission_suggestions` and the others had them, but that is one sample and not documented, so the gate must read the rules from the settings files. Because Claude Code draws the prompt while the hook runs, a key the person presses in that window may answer it (not tried), and a slow hook is a visible flash; the hook must stay fast. Codex treats exit 2 as a deny, which matches the plan's rule that the hook never exits 2. Codex delays its prompt by the whole hook time on a timeout, so the planned `timeout: 10` costs a Codex user up to 10 seconds per prompt when the hook hangs. Codex lets a hook `allow` skip the reviewer, so in `review` mode the hook must print nothing, as planned.

**Accepted limits:** One run per case on one account, macOS only. The `ask` rule finding rests on one project-level rule on `Bash`; no user, local or managed rule and no user-level Claude Code hook were tried. Not measured: the classic Claude Code renderer (`CLAUDE_CODE_NO_FLICKER=0`), the `bypassPermissions` and `dontAsk` modes, a Claude Code auto mode prompt caused by its classifier rather than a rule (the probe ran only harmless commands, which the classifier allowed), Codex `ask` and `deny` rules (`execpolicy` or `prefix_rule`), Codex in its other sandbox modes and collaboration modes and the `permission_mode` values there, a hook file in a Codex project `.codex/hooks.json`, MCP tool calls, Claude Code sandboxed network requests, Windows and Linux, and the start time of `agnostic-ai hook approve`, which does not exist yet. The script hook ran in 30 to 260 ms. Whether a running companion scan lands in the short wait was not measured; the status file shows it can.

**Revisit when:** Claude Code documents how `PermissionRequest` hooks rank against `ask` rules, or adds a field that names the rule behind a prompt; or Codex adds the active reviewer to the hook input.

## 023: The macOS companion is signed with self-signed certificates

**Date:** 2026-11-21

**Context:** Ad hoc signing made the app's designated requirement its code hash, so each update lost the Accessibility grant the companion needs to paste ([#3601](https://github.com/Chemaclass/agnostic-ai/issues/3601)). Apple ties privacy grants to the designated requirement, and the signer in it prevents impersonation ([TN3127](https://developer.apple.com/documentation/technotes/tn3127-inside-code-signing-requirements/)). The project has no Apple Developer ID.

**Decision:** Sign with self-signed certificates and pin each one in the requirement: a certificate made on each Mac for `agnostic-ai companion install`, and one project certificate, kept in the `COMPANION_SIGNING_P12` secret, for the release disk image. A release job of its own signs the disk image, so the key never sits beside the build, which runs dependency code. [macOS companion signing](companion-signing.md) has the details and the manual steps.

**Options not taken:**

- **Apple Developer ID:** needs a paid Apple account. It would also allow notarization, but the maintainer chose not to have one.
- **Requirement on the bundle identifier alone:** keeps the grant, but any program that copies the identifier meets the rule. A local `codesign` check accepted two different programs with it.
- **One certificate for both paths:** the terminal installer signs on the user's Mac, so it cannot hold the project key.
- **Passwords on the keychain or the `.p12`:** the installer must sign without a prompt, so a per-Mac password would sit on the same Mac as the key. In CI it would be a second secret beside the first. The `.p12` has the fixed password `agnostic-ai` only because macOS cannot import one without a password.

**Accepted limits:** A program running as the same user can read the per-Mac key and sign a copy that macOS accepts. Switching between the disk image and the terminal installer resets the grant once. A new project certificate resets it for every disk image user. Gatekeeper still reports an unidentified developer, as it did with ad hoc signing.

**Revisit when:** the project gets an Apple Developer ID, or Gatekeeper starts treating untrusted self-signed apps differently from ad hoc ones.

## 024: iTerm2 gets sent text wrapped in bracketed paste markers

**Date:** 2026-11-21

**Context:** The companion switches to, names, opens tabs in and types into iTerm2 sessions ([#3843](https://github.com/Chemaclass/agnostic-ai/issues/3843)). Terminal and Ghostty already do all four (017). iTerm2's scripting dictionary has a window, tab and session model, and a session (one pane) has a read-only `tty`.

**Decision:** The launcher finds the session whose `tty` matches and runs `select` on its window, tab and session, so a split pane is selected too. A tab is named with `set name` on the session. A new tab is `create tab with default profile` in the current window, or `create window with default profile` with none open, and the command goes in with `write text`. Sent text goes in with `write text ... without newline`, wrapped by the script in the bracketed paste start and end markers.

**Why:** In iTerm2's source (`PTYSession+Scripting.m`, `handleWriteScriptCommand`), `write text` writes the text straight to the terminal, as typed, and only adds a carriage return when `newline` is on. It is not a paste, so a program that asks for bracketed paste would read each newline of a sent message as Enter. Every tool the server types into asks for bracketed paste (017), and the server already removes any marker from the text, so the markers the script adds cannot be closed early. `write text` needs only the Automation consent that focus already needs, unlike Terminal's Cmd+V, which needs Accessibility. The command of `create tab` is not used: it replaces the login shell, so the tab closes when the command ends and the shell profile's PATH is missing.

**Accepted limits:** iTerm2 was not installed where this was built, so none of the scripts ran against it; their shape follows iTerm2's dictionary (`iTerm2.sdef`) and source, and the read-only checks in #3843 on iTerm2 3.7.9. Not checked: whether Claude Code and Codex take the markers and the line feeds inside them as one paste when `write text` sends them as typed bytes, which is what keeps a message of several lines from submitting line by line; whether a title set by the shell or Claude Code replaces the name (`set name` sets the session's profile name, which the profile's title settings decide whether to show); whether `select` and `activate` bring forward a window on another Space or a minimized one; a session in a hidden hotkey window, which may need `reveal hotkey window`; tabs of tmux integration (`tmux -CC`), whose shells belong to tmux ([#3846](https://github.com/Chemaclass/agnostic-ai/issues/3846)); which app the Automation prompt names; and iTerm2 versions before 3.7.9. A failed match answers that no tab shows the terminal, as for the other apps.

**Revisit when:** iTerm2 changes `write text` into a paste, or a hand check finds one of the limits above breaks a send or a switch.

## 025: WezTerm is driven by `wezterm cli`, not AppleScript

**Date:** 2026-11-21

**Context:** The companion switches to, names, opens tabs in and types into WezTerm sessions on macOS ([#3844](https://github.com/Chemaclass/agnostic-ai/issues/3844)). WezTerm has no AppleScript dictionary. Its own command, `wezterm cli`, talks to the running app over a local socket.

**Decision:** A second kind of tab driver runs a command instead of a script (`commandTabs` in `internal/conversations/terminal/command_tab.go`); kitty and tmux can use it too. For WezTerm, `list --format json` finds the pane whose `tty_name` is the session's terminal. Focus runs `activate-pane` and then `open -a WezTerm`. A name goes in with `set-tab-title`. Sent text goes on standard input to one `send-text` call, a paste, so it has no argument size limit and another send to the pane cannot land inside it. A new tab is `spawn`, which prints the new pane's id, then `send-text --no-paste` with the command and a carriage return. Every call passes `--no-auto-start`. The name and the new-tab command are each their own argument after `--`, so no shell reads them and no value reads as an option. The command comes from `/Applications/WezTerm.app` or `~/Applications/WezTerm.app`, else from PATH, since the companion started from Finder has no shell PATH. When the command is missing or cannot reach the app, a switch brings the app forward and says where the session runs, and a resume opens a Terminal window instead. Sent text goes in only after the pane is in front.

**Why:** In WezTerm 20240203 source, `activate-pane` makes the mux set the pane's tab active in its window and the pane active in its tab (`wezterm-mux-server-impl/src/sessionhandler.rs`, `SetFocusedPane`), so no separate `activate-tab` is needed. `send-text` without `--no-paste` sends a paste, which WezTerm brackets when the program asks for it, so several lines never submit one by one, as with Ghostty (017). `--no-auto-start` keeps `wezterm cli` from starting a hidden mux server that shows no window. Focus, naming and sending pass `--pane-id`, so `WEZTERM_PANE` in the server's own environment never picks their pane. `spawn` does read it, so `conversations start` run inside WezTerm opens its tab in that window; elsewhere `spawn` picks the window of the pane last in focus. WezTerm needs no macOS Automation consent.

**Accepted limits:** WezTerm was not installed where this was built, so none of the commands ran; their shape follows WezTerm's source at the 20240203 release. Not checked: which window comes forward when the session's window is not WezTerm's front one (`open -a` brings the app, and `activate-pane` does not raise a window); several WezTerm apps or a separate mux server, where `list` answers for the one `wezterm cli` finds; panes of an SSH or remote domain, which have no local `tty_name` and so are never matched; WezTerm installed outside the two app folders and PATH, or two copies of WezTerm, where the command found first may not match the running app; whether the tab bar shows the name, which a custom `format-tab-title` can replace; whether `spawn` works with no WezTerm window open; and a paste of several hundred KB, which the 20240203 source writes to the pane with one `write` call rather than a loop, so a short write could drop its tail.

**Revisit when:** a hand check finds the wrong window in front after a switch, or WezTerm adds a way to raise a window from `wezterm cli`.

## 026: kitty is driven over the socket that `listen_on` opens, found from its process

**Date:** 2026-11-21

**Context:** The companion switches to, names, opens tabs in and types into kitty sessions on macOS ([#3845](https://github.com/Chemaclass/agnostic-ai/issues/3845)). kitty takes commands from other programs only through remote control (`kitty @`), which is off by default. The issue planned to read `KITTY_LISTEN_ON` and `KITTY_WINDOW_ID` from each session's environment.

**Decision:** The person turns remote control on with two lines in `kitty.conf`: `allow_remote_control socket-only` and `listen_on unix:/tmp/kitty-{kitty_pid}`. The server reads no environment. It finds the kitty process that started the session's terminal in the process table, and talks to `unix:/tmp/kitty-<that pid>` with the command driver from 025, only when this user owns that socket, since any user can make one in `/tmp`. `kitty @ ls` gives each kitty window's first process (`pid`), and the window whose first process runs on the session's terminal is the one. Focus is `focus-window --match id:<window>`, then `open -a kitty`. A name goes in with `set-tab-title --match window_id:<window>`. Sent text goes in with `send-text`, after the window is in front, wrapped by the server in the bracketed paste markers. A new tab is `launch --type tab`, which prints the window id, then `send-text` with the command and `\r`. Each value is its own argument after `--`, with backslashes doubled. Without the socket, a switch brings kitty forward and gives the two lines, and a resume opens a Terminal window.

**Why:** Reading environments would hold more of each process than the server needs, and a tmux server started in kitty passes stale kitty variables to every later pane. In kitty 0.51.0 source, `expand_listen_on` (`kitty/main.py`) puts the pid in a unix path, and adds `-{kitty_pid}` to a `kitty.conf` value that has none, so `unix:/tmp/kitty` and `unix:/tmp/kitty-{kitty_pid}` both give `/tmp/kitty-<pid>`; kitty listens only when `allow_remote_control` allows it (`kitty/boss.py`). `focus-window` calls `set_active_window(window, switch_os_window_if_needed=True)` (`kitty/rc/focus_window.py`). The `kitten @` parser expands ANSI C escapes in `send-text` and `set-tab-title` arguments (`tools/cmd/at/send_text.go`, `tools/utils/shlex/ansi_c_escapes.go`), where `\\` gives one backslash, so doubling keeps a message as written; `--` ends the options (`tools/cli/parse-args.go`). kitten sends text in parts of 2048 bytes (`tools/cmd/at/send_text.go`), and kitty's own `--bracketed-paste` wraps each part, so a long message would arrive as several pastes; the server wraps the whole text once instead, as for iTerm2 (024), and every tool typed into asks for bracketed paste. The parts are base64 bytes, so a character split between two parts arrives whole. A window's `pid` is its first process: the shell in 0.51.0, which skips the `/usr/bin/login` wrapper, or that wrapper in older versions; both run on the terminal.

**Accepted limits:** kitty was not installed where this was built, so no `kitty @` command ran; their shape follows kitty's source at the 0.51.0 release. Remote control lets any program of the same user control kitty, and the docs say so. Not checked: a `listen_on` other than those two (another path, one given on the command line, a TCP address, or an abstract socket), which the server does not find and reports as remote control off; whether `focus-window` and `open -a kitty` bring forward the right OS window; kitty versions without `--bracketed-paste auto` or the `window_id` tab match; and `conversations start` from kitty when its process chain is not traced, since kitty sets no `TERM_PROGRAM`. A new tab goes to kitty's active window, in the first kitty process when several run. The resume command is sent right after `launch`, before the new shell has started; that the shell keeps it was not checked, here or for WezTerm (025).

**Revisit when:** a hand check finds one of these limits breaks a switch or a send, or people ask for a `listen_on` the server does not find.

## 027: A tmux pane is shown through the client attached to its session, found by socket

**Date:** 2026-11-21

**Context:** A session inside tmux has the tmux server as its ancestor, not a terminal app, so the companion could not switch to it in any terminal ([#3846](https://github.com/Chemaclass/agnostic-ai/issues/3846)).

**Decision:** `hostOf` marks a session whose ancestor is a tmux server (a `tmux` process with no terminal) as shown in tmux and keeps that server's pid. A switch then lists the sockets in the folder tmux uses for this user (`$TMUX_TMPDIR`, else `/tmp`, then `tmux-<uid>`), and asks each `list-panes -a` for `#{pid}`, `#{pane_tty}`, `#{pane_id}`, `#{session_id}` and `#{window_id}`. The pane on the session's terminal, on the server with that pid, is the one; grouped sessions list it once each. `list-clients` gives the clients attached to those sessions, and the most recently active one (`#{client_activity}`) is the one shown. `select-window -t <session>:<window>` in that client's session and `select-pane` on the pane, then the switch goes on as for any session, to that client's terminal tab, with replies that still name the session's own process. A `claude attach` viewer inside tmux is not used for a background session, which keeps opening its own tab as before. With no client attached, or tmux not reachable, the reply stays as before this change. Naming the tab, sending text and opening a new tab do not use tmux.

**Why:** The server's pid ties a pane to one server without reading the session's environment for `TMUX`; two servers can show the same terminal device over time, and the pid keeps the wrong one out. Picking the most recently active client follows where the person last typed, where refusing would leave a common setup (two tabs on one session) without a switch. No command moves a client to another session (`switch-client`), since that changes what a tab shows without the person asking in that tab. tmux is found in Homebrew's folders first, since the companion started from Finder has no shell PATH.

**Verified:** On tmux 3.8, with a test server on its own socket and a client attached through a pseudo terminal: `list-panes` and `list-clients` gave these formats, the pane's shell runs under a tmux server with no terminal, `select-window` and `select-pane` with a pane id moved the client to that pane, two clients gave the more recent one, a detached session gave none, and with grouped sessions the window changed only in the session of the client shown. The outer tab step is the existing Terminal, Ghostty, iTerm2, WezTerm and kitty code.

**Accepted limits:** iTerm2's tmux integration (`tmux -CC`), nested tmux, and tmux over SSH were not checked. A socket outside the tmux folder, as with `tmux -S <path>`, is not found, nor is one under a `TMUX_TMPDIR` that the server's own environment lacks, as for the companion started from Finder while a shell profile sets it. Selecting the window changes it for every client attached to that session.

**Revisit when:** someone asks for text sending or naming in tmux (`send-keys -l` and `paste-buffer -p` could do both), or a hand check of `tmux -CC` shows it needs its own path.

## 028: A Claude Code permission hook may hold a request for 300 seconds, and the server withdraws it when the terminal answers

**Date:** 2026-11-22

**Context:** [#3906](https://github.com/Chemaclass/agnostic-ai/issues/3906) answers a permission prompt from the companion row. The approvals hook writes the request to a file, waits for a decision file, and prints the native allow or deny. Decision 022 measured a hook that answered after 3 seconds. Three questions were open for Claude Code: what happens to a hook that still waits when the person answers in the terminal, whether a reply after minutes still closes the prompt, and what `prompt_id` names. Measured on Claude Code 2.1.330 with Haiku on macOS, driven by script in tmux 200 columns wide, as in decision 022: a scratch project with one hand-written `PermissionRequest` hook in `.claude/settings.json` (`timeout: 400`), started with `--setting-sources project,local` and `--permission-mode default`. The hook logged its input and signals, and printed a reply read from a file the probe wrote. Triggers were `touch` in the scratch project.

**Decision:** Slice 1 holds a Claude Code request for 300 seconds, with the hook entry timeout at 310. The hook enforces the time itself and removes its record on every exit path. Because Claude Code does not stop a hook when the terminal answers, the server withdraws a held request whose session no longer waits for permission: it writes `release`, so the hook exits without a reply. It does so only for a record older than 5 seconds, since the hook writes its record before Claude Code records the wait, and only in a list of every folder. A request is tied to one call by a random id and a digest of the tool, session, call and raw `tool_input`, not by `prompt_id`. A row shows a held request only when its tool and short detail match the call its transcript shows waiting.

**Findings:**

| Question | Result |
|---|---|
| The person presses 1 in the terminal while the hook waits | The call ran. The hook got no signal and kept running: still alive 41 s later, with its parent alive. |
| That hook then replies `deny`, 46 s after the terminal answer | Ignored: nothing changed on screen or in the transcript. |
| The session status file after the terminal answer (polled every 10 ms) | `waiting` / `permission prompt` turned to `busy` within 31 ms. |
| `allow` after 88 s | The prompt was on screen for the whole wait, then closed, and the call ran with `Allowed by PermissionRequest hook`. |
| `allow` after 296 s | Same: the prompt closed and the call ran. |
| `prompt_id` | The `promptId` of the user message that started the turn, in the transcript. Two calls in one turn had the same `prompt_id`, so it does not name a request. |

End to end with `agnostic-ai hook approve` built from this branch, a server started as the companion starts it (`serve --scope user --api-only --stop-with-stdin`, port 4398) and a temporary `AGNOSTIC_AI_HOME`:

- The pending record appeared 1.6 s after the message was sent, model time included, and the list showed it on the row with the whole command.
- `POST /api/approvals/decide` with `approve` closed the terminal prompt, the call ran with `Allowed by PermissionRequest hook`, and `approvals log` read `approved by companion`.
- With `deny`, the call was blocked with `Denied by PermissionRequest hook` and the agent quoted "Denied in the agnostic-ai companion".
- No click: the hook removed its record 299.9 s after writing it and printed nothing. The terminal prompt was still open, the row showed the plain pill, the log read `asked (companion)`, and pressing 1 then ran the call.
- Pressing 1 in the terminal: the next list read showed no request, the pending folder was empty, and a later `POST` for that id answered 404. The log read `asked (companion)`.
- With `approvals.companion` turned off while the server ran, `companion.live` was gone within 6 s, and the next request wrote no record and showed the terminal prompt at once.
- The route answered 405 to GET, 415 without the JSON content type, 403 to another origin, 421 to another Host, and 409 to another digest, which left the record in place.

**Why:** The prompt stays on screen while the hook runs (decision 022), so a long hold never delays the terminal answer; 296 s worked, so the planned 300 s stands. A hook left running after a terminal answer would keep showing buttons that answer nothing, so the server must withdraw it from the session state, which changes within tens of milliseconds. `prompt_id` cannot tell two calls of one turn apart, so the digest of the full input carries that job.

**Accepted limits:** One run per case on one account, macOS only, in the fullscreen renderer. Not measured: a hold past 300 s, the classic renderer, several prompts of one session at once (whether a late allow from an old hook could answer a newer prompt), how long Claude Code takes to record its wait after the hook starts (the 5 s grace rests on the 1.1 s of decision 022), Linux, and a click in the companion's own window (the route was called directly; the panel is covered by the preview tests). Codex: decision 029.

**Revisit when:** Claude Code adds a per-request id to the hook input, stops a hook when the prompt is answered elsewhere, or draws its prompt only after the hook ends.

## 029: A Codex permission hook may hold a request for 60 seconds, and the held request is the row's wait

**Date:** 2026-11-22

**Context:** Slice 2 of [#3906](https://github.com/Chemaclass/agnostic-ai/issues/3906) lets the companion answer a Codex permission prompt. Codex shows its prompt only after the `PermissionRequest` hook ends (decision 022), so a hold delays the terminal. Measured on Codex 0.171.0 with its default model, on macOS, in tmux 200 columns wide, with a temporary `CODEX_HOME` holding the hook in `hooks.json` (`timeout: 70`, a `statusMessage`), `approval_policy = "on-request"` and `sandbox_mode = "read-only"`, in a scratch project. A script hook came first, then `agnostic-ai hook approve` built from this branch with a server started as the companion starts it (port 4398) and a temporary `AGNOSTIC_AI_HOME`.

| Question | Result |
|---|---|
| What the terminal shows while the hook waits | The working line reads `Working (5s • esc to interrupt) · Waiting for your answer in the agnostic-ai companion, then asks here`. |
| Esc while the hook waits | The turn stopped (`Conversation interrupted`). The hook process was gone within 1 s and its TERM trap never ran, so it gets no chance to clean up. |
| `deny` after 5 s | `Blocked by hook` with the message; the agent said the call did not run. |
| `allow` after 50 s | The call ran with no prompt. |
| The hook exits with no output | The Codex prompt showed within the script's 1 s poll; with `agnostic-ai hook approve` and **Answer in terminal**, 0.1 s after the click. |
| `apply_patch` input | `tool_name` `apply_patch`, `tool_input` `{"command": "<the whole patch>"}`, with paths relative to the project. |

End to end:

- The record appeared 3.9 s after the message was sent, model time included. The row turned `blocked`, waiting on the call with the whole command, and counted in **Needs you** 1.9 s later.
- Approve ran the call, Deny blocked it with "Denied in the agnostic-ai companion", and the log read `approved by companion` and `denied by companion`.
- No click: the Codex prompt showed 60.2 s after the record, the folder was empty, and the log read `asked (companion)`.
- Esc: the hook was killed and left its record; the next list read removed it, since its process was gone, and the row was no longer blocked.
- An `apply_patch` edit showed as the whole patch, with the row naming `README.md`, and Approve applied it.
- Upgrade: with the old entry (`timeout: 10`, no status line) trusted in a temporary `CODEX_HOME`, the new entry made Codex stop at startup with `Hooks need review` and `1 hook is new or changed`.

**Why:** A Codex terminal user waits for the whole hold, so it is short, the hook entry says why in the status line, and **Answer in terminal** ends it at once. Codex writes nothing to its rollout while the hook holds, so without the record the row would read as working for 5 minutes; the record is the wait signal. Codex kills the hook on Esc without a signal it can catch, so the server's process check is what removes the record.

**Accepted limits:** One run per case on one account, macOS only. Not measured: Linux, Codex in `review` (the hook does not hold there, by design), network and MCP prompts (not shown, so not held), a Codex hook in a project `.codex/hooks.json`, several prompts of one session at once, and a click in the companion's own window (the route was called directly; the panel is covered by the preview tests). A held Codex request on a row outside the current page or search does not add to **Needs you**. A Codex request that no live row on the unfiltered first page can show (a hidden chat, a subagent, a thread not read as live) is released after 5 s, so Codex shows its own prompt.

**Revisit when:** Codex shows its prompt while a hook runs, writes a wait to its rollout, or adds a per-request id to the hook input.

## 030: Name the app Agnostic Companion

2026-11-27 · [#4048](https://github.com/Chemaclass/agnostic-ai/issues/4048)

The companion has its own downloads and runs as a sibling of agnostic-ai. The program builds as `agnostic-companion` and installs on macOS as `Agnostic Companion.app`. The CLI manages it through `agnostic-ai companion`. Its module stays at `github.com/chemaclass/agnostic-ai/companion`, the repository path that `go install` needs.

The app uses the bundle and single-instance ID `dev.agnostic-ai.companion` and each installer reuses its signing identity. macOS uses those identities for Accessibility and Automation permissions. The settings and data live under the user's `agnostic-ai/` configuration folder. The Linux window ID keeps existing Sway rules working.

The terminal installer moves the app it manages under the new name and transfers any login entry. A disk image update replaces the app at its installed path, so the path used by Dock shortcuts and the CLI link stays available. The app's display name comes from the bundle.

Stable releases publish the old-layout disk image alongside the new downloads through v1.0.0 and for at least 30 days after the first renamed release, whichever is later. Earlier CLI versions fetch their own release, so the old tarballs remain available at their original tags. [#4060](https://github.com/Chemaclass/agnostic-ai/issues/4060) tracks removal of the old disk image and transition code.

The stable release before the rename must include the different-signer check from [#4046](https://github.com/Chemaclass/agnostic-ai/pull/4046) and verify it with the old layout. The rename ships in a separate stable release before v1.0.0. The [v0.99.0 signed release check](companion-signing.md#local-signer-refusal) records earlier evidence for the signer requirement.

## 031: Sync saves its outputs with a few drive flushes per run

2026-12-04 · [#4469](https://github.com/Chemaclass/agnostic-ai/issues/4469)

A sync that succeeds and changed files saves them to disk before it returns, on macOS and Linux. It saves the outputs, writes the state file, then saves the folder that names the state file. A sync that changed nothing flushes nothing.

- macOS: a plain `fsync` on each changed file and on each folder above it, eight files at a time, then one `F_FULLFSYNC` per file system. The state file adds two more `F_FULLFSYNC` calls: one for its bytes as it is written, one for its folder.
- Linux: one `syncfs` per file system that holds a changed file, then an `fsync` of the state file's folder.
- Windows and other systems: no flush. None is implemented there.

**Why:** Go's `File.Sync` on macOS empties the drive cache on every call, 5 to 10 ms per file, which is minutes for the 24,000 outputs that the 500-spec benchmark project writes for every target. The drive cache only needs emptying once, after every file is with the drive: `fcntl(2)` says an `F_FULLFSYNC` also saves what was `fsync`'d on the same device before it. Flushing after the renames, from the list of changed paths the report already holds, keeps the write path untouched. An earlier prototype flushed each new file before its rename and measured 2 seconds on a third as many files.

The outputs go to disk before the state file is written, so after a flush that worked, a state file that outlives a power cut never names bytes that did not.

**Measured:** the sync times are in [#4469](https://github.com/Chemaclass/agnostic-ai/issues/4469). On macOS a plain `fsync` of a file that was written, closed and renamed returns in about 2 microseconds, against 20 to 30 for a file still open.

**Accepted limits:**

- No power cut was tested. The design rests on the documented behavior of `fsync`, `F_FULLFSYNC` and `syncfs`.
- On macOS the plain `fsync` after the rename finds almost nothing left to do. The design assumes that is because the kernel hands a file's bytes to the drive when the file is closed, and that the `F_FULLFSYNC` then saves them. Nothing here proves it.
- The promise covers a power cut after a sync that succeeded. A power cut during a sync can still leave an output empty, since each rename happens before the flush. A failed sync puts its outputs back without a flush.
- When the flush fails, sync reports it and still writes the state file, so the next sync does not flush those outputs again.
- A file or folder that cannot be opened for reading is passed over, and so is a file system that refuses `fsync` or the whole-drive flush, such as some network mounts. Sync does not report it.
- `syncfs` also writes other programs' pending data on the same file system, so its time depends on what else is running. There is no switch to turn the flush off.
- Not flushed: the files of a shared skills folder that sync turns from a link back into a copy, and the personal memory files sync seeds.

**Revisit when:** someone needs the flush on Windows or needs to turn it off, or a report shows an empty output after a power cut on macOS or Linux.

## 032: In yolo the approvals hook approves every call, answers questions with the first option, and asks only for your own rules

2026-12-05 · [#4624](https://github.com/Chemaclass/agnostic-ai/issues/4624)

In `yolo` the `PermissionRequest` hook approves every request in every permission mode and for every route (Claude Code, Codex, Kiro, Qwen Code, Qoder). It no longer has rules of its own for deletes, `git push`, publishing, network access, credential files, files outside the project, the approvals policy or the spec folders. It still asks for:

- a match in `approvals.always-ask`;
- an ask rule from the tool's own settings, read as decision 022 requires;
- a protected path from the project's settings specs with `decision: ask` or `deny`, and a shell command or any other tool input that names one, a path under one, or a folder inside the project that holds one. A shell command the hook cannot read word for word asks only when its text holds a protected path's literal text;
- a request it cannot read: a broken payload, config or settings spec;
- `ask` set by `AGNOSTIC_AI_APPROVALS`, the project config, or a `tools` or `projects` entry.

For Claude Code, `AskUserQuestion` gets each question's first option through the allow reply's `updatedInput` (`questions` echoed back plus `answers`, question text to label). A multi-select question gets its first option alone. A question with no options, a repeated question text, or input the hook cannot read stays with the person. `ExitPlanMode` is approved with its input unchanged. The log records an answered question as `answered`, with the first question and its option shortened and checked for credentials. An answered question never waits for the companion hold and never shows as "Asks you a question". Codex refuses `updatedInput`, and Kiro, Qwen Code and Qoder document no way for a hook to supply an answer, so their question calls ask.

The Qwen Code and Qoder hooks no longer stay silent by approval mode: Qwen's `tools.approvalMode` and Qoder's `defaultPermissionMode` no longer matter, and Qoder's own guard on dot files and dot folders is approved like any other call.

**Measured:** Claude Code 2.1.337 with Haiku on macOS, with the hook from a `--settings` file pointed at a built binary and a throwaway `AGNOSTIC_AI_HOME`, `--setting-sources project,local`, in a project with no protected paths. In manual, auto and bypass-permissions mode a session made a temp folder, kept its path in a variable, deleted it through the variable, and ran `curl` to example.com; every call was logged `approved` and ran. In bypass-permissions mode, `rm -rf "$D"/*` triggers Claude Code's "Dangerous rm operation" check, which "cannot be auto-allowed by permission rules": without the hook the call was denied, with the hook it was approved and ran. In an interactive manual-mode session, three `AskUserQuestion` calls (one question, two questions, one multi-select) came back to the agent as `"Should I merge them?"="Merge all twelve (Recommended)"`, `"Which database?"="Postgres", "Which port?"="5432"` and `"Which checks should run?"="Lint"`. In plan mode, `ExitPlanMode` returned "User has approved your plan" and the session left plan mode and ran the plan. In `-p` mode Claude Code offers no `AskUserQuestion` tool.

**Why:** the maintainer wants `yolo` to mean what its name says, for sandboxes and throwaway worktrees where a prompt costs more than a mistake. The fixed rules asked for calls the person had already chosen to allow by picking `yolo`, and agents stalled on them. Rules the person or the project wrote are kept, because a hook allow skips the tool's own ask rules (decision 022) and the person would lose a prompt they asked for. Protected paths are the one project-level guard that names files, so the shell parser stays only to find a protected path in a command. A shell call asks for a file rule or a protected path only when it names the guarded path: asking whenever such a rule exists made every command ask in this repository, whose built files sync turns into `Edit` ask rules.

This replaces these limits of decision 022: the `bypassPermissions` mode is now measured, and the question tools it saw reaching the hook are now answered instead of left to the person.

**Accepted limits:**

- The hook approves deletes, pushes, network access, package installs and reads of credential files. The docs say so and tell the person to use `yolo` only where a mistake is cheap.
- A first option is not always the safe one. The docs tell people to brief agents to put the safe choice first.
- A shell command can reach a guarded file without naming it, with a glob from the project root, a variable, `git reset --hard` or a script, and then it is approved. The project folder, `.`, `..` and folders above the project do not count as naming a guarded path.
- The agent can edit the approvals policy, its log and the tool settings without a prompt, unless a rule of the person's covers them.
- A `Bash` rule is matched against the command as written, behind common wrappers such as `env`, `sudo` and `timeout`, and inside `bash -c` and `eval`. An alias, a command piped into a shell, or an option before a subcommand such as `git -c x=y push` hides the command from a prefix rule, as it does in Claude Code's own matching. A rule of more than one word asks for any command with a variable or `$(...)`.
- A `Read` or `Edit` rule asks for a shell call only when the command names a matching path, a path under it or a project folder that holds it, and a `Read` rule asks for a search of such a folder. A rule in parentheses for a tool the hook does not read, other than a WebFetch domain or a subagent or skill name, asks for every call of that tool.
- Words inside prose of other tools do not count as folders.
- Not measured: `dontAsk` and accept-edits modes, the dangerous rm check outside bypass mode, Linux, and question calls in Codex, Kiro, Qwen Code and Qoder.

**Revisit when:** a vendor documents how a hook answers its question tool, Claude Code stops honoring a hook allow for its own safety checks, or people ask for a middle mode between `review` and `yolo`.

## 033: Approving reads only is the tool's own allow list, not a hook mode

2026-12-08. Issue [#4949](https://github.com/Chemaclass/agnostic-ai/issues/4949) asked for a mode that approves read-only calls and asks for the rest.

**Decision:** no `read-only` approvals mode. The docs show a home settings spec with `permissions.allow` instead.

**Why:**

- A hook approval skips the tool's own ask rules and safety checks (decisions 022 and 032). A native allow rule keeps them.
- Approving needs a matcher where every command of a list matches, with no redirects, no unsafe flags and no outside paths. The matcher in the hook is built to ask, so it treats text it cannot read as a match. #4642 removed the table that approve-by-program needed, because agents stalled on it.
- The hook exists for 5 tools and never on Windows. All 5 have an allow list of their own.

**Revisit when:** a user needs this on a hook-route tool whose allow list sync cannot write and names the tool, or a vendor's hook allow starts to honor the tool's own checks.

## 034: A session's tokens are counted for today, from the tool's own records, with no price

2026-12-08 · [#4950](https://github.com/Chemaclass/agnostic-ai/issues/4950)

The conversations list gives each Claude Code and Codex row the tokens it used since the server's local midnight, split into new input, cache reads, cache writes and output, and one total for today. It gives no price and no lifetime count.

- Claude Code writes the usage of one model call on each line of that call, one line per content block. Counting every line doubled the figure in a real transcript (1,724 usage lines for 884 calls), so each `message.id` counts once, the line with the larger output winning.
- A Claude Code session's subagents write their own files, and they held more than half its tokens in a measured session. A row counts the subagent files written today, picked by modification time before they are opened. A long session keeps hundreds of them, so the full listing runs once a minute or when the subagents folder changes; between listings a refresh checks only the files written in the last two minutes.
- Codex writes the thread's running total on each `token_count` event, and its `input_tokens` includes cached input. Today is the last total minus the last one before midnight, with cached input taken out of `input`.
- A Codex subagent is a thread of its own, with its own rollout, and subagent threads held 43% of the tokens in the measured thread index. A Codex row adds the growth of every thread below it in the spawn chain, found through the parent links the working-subagents count already reads, each thread kept at zero or more on its own. A thread below whose index entry was last written before midnight is not opened, so the fill still reads only today's files. A rollout two rows share, such as a subagent thread that is also listed, counts once in the total. See [Counting today's tokens](benchmarks.md#counting-todays-tokens).
- The fill keeps a read position per file and reads only the lines written since, outside the scan lock. Reading only today's files was 336 MB on the measured store, against 1.5 GB for the whole files of the same four sessions. See [Counting today's tokens](benchmarks.md#counting-todays-tokens).

**Why:** today is the one unit both the rows and the total can share at a bounded cost: a lifetime count per Claude Code row needs a full read of every listed transcript. For a session started today, the runaway case the issue describes, the two are the same number. No price, because most local users pay a flat subscription, where list prices read as a bill they never get; a correct price also needs counts per model, the service tier, the cache write split and a maintained price source.

**Accepted limits:** a Codex row leaves out archived subagent threads and those whose index entry names no parent, such as review threads (93 of 701 on 2026-12-10). A thread whose parent subagent is missing from the index, archived or with no parent link, is left out together with every thread below it. A Codex subagent's tokens can show up to a minute late when its rollout is not watched, that is when no process holds it or the working count is unknown. Runs a program started are not listed and not counted; a call written in two subagent files of one session counts twice (0.17% of lines measured); a Claude Code subagent that works past midnight while its parent writes nothing shows on the parent's next write. A subagent file that was quiet and is written again, or a new file in a nested workflow folder, is counted at the next full listing, up to a minute late. A list is kept only when it was taken over 2 seconds after the folder last changed, comparing the server's clock with the folder's time; a file system clock running ahead makes every refresh a full listing, which costs time but keeps the counts right. Calls are not deduplicated across top-level transcripts: over the 7 days to 2026-12-10, no model call appeared in two of them (9,305 calls in 31 files), so a resumed or forked session did not copy earlier usage lines.

**Revisit when:** someone maintains a price source and the list can tell API billing from a subscription, or a third tool records usage locally.

## 035: Ctrl-C cancels the root context only while code that reads it runs, and a canceled command exits 130

2026-12-10 · [#5065](https://github.com/Chemaclass/agnostic-ai/issues/5065)

`main` makes the root context with `cli.SignalContext`, and `cli.Execute` runs the command with it. A command reads the context from `cmd.Context()` and passes it as the first argument to what it calls. Nothing keeps a context in a struct field or a package variable.

The context does not listen for signals at first. A command listens only while it runs code that reads the context: it calls `release := cancelOnSignal(cmd.Context())` right before the first blocking call that reads the context, after any wait that does not (stdin, a prompt), and calls `release()` when that section ends. Release returns the context's error, so a signal that lands as the section ends, after its last call read the context, still stops a command with more work after it. While armed, the context listens for `os.Interrupt` and `syscall.SIGTERM`; the first signal cancels it and stops listening, so a second one ends the process at once. Release with no signal stops listening and gives the default action back. Arming an armed context returns a release that only reports the context's error, since the outer section owns it, and after a signal the context stays canceled and arming does nothing. Outside an armed section, and in a command that never arms, the first signal ends the process as before. A context `SignalContext` did not make, such as a test's or the one `serve` passes to an in-process run, has nothing to arm. On Windows, Ctrl-C and Ctrl-Break arrive as `os.Interrupt`, and closing the console, logging off or shutting down as `SIGTERM`, after which Windows ends the process anyway.

Armed today: `install-hook` for its whole run; `import reconcile` while it plans, so the guided upgrade prompt that may follow keeps the default; `hook worktree-remove` after it has read its payload; `hook worktree-refresh` around its registration check and around its setup run, not while it loads the project; and `sync --watch` from the start of its watch path, which includes the first sync pass, as its own handler did before. When every command arms, `main` listens from the start and `cancelOnSignal` goes.

A command that returns an error once the context is canceled has been interrupted, and exits with status 130, the status a shell reports for a job stopped by Ctrl-C and the one an interrupted `import` already uses. When the error is the cancel itself (it wraps the context's error, as the `git` helpers make it), it prints `interrupted`. Any other error, such as a write that runs to its end and then fails or a completion marker the cleanup could not remove, prints `interrupted: <error>`, so its cause is not lost. The interrupted error does not unwrap: the run prints its text and exits 130, with no fix hint and no recovery offer. A command that returns no error, such as `sync --watch` after it stops watching, still exits 0.

A child process started with `exec.CommandContext` is killed when the context is canceled. A process that starts a tree of its own goes through `internal/ownedprocess` instead, which stops the whole tree. A write is never canceled halfway: a `git` call that writes, such as `git config` or `git worktree remove`, runs with `context.WithoutCancel`, and a `git status` run to check runs with `--no-optional-locks`, so a kill cannot leave `index.lock` behind.

**Why:** before this, a Ctrl-C sent to agnostic-ai alone, as a tool or a timeout does, ended it and left its `git` child running. One context from the top lets each command stop its children and return through its normal error path. Listening only once a command arms keeps one signal, such as `timeout` without `-k` or an editor stopping its child, able to end a command whose calls do not read the context yet; a caught signal would pass unnoticed there.

**Accepted limits:**

- In a terminal, Ctrl-C also reaches the children. A child can die of it before the signal cancels the context, and its command then fails with the child's error: the run prints `interrupted: <the child's error>` and exits 130, or, when the command returns before the cancel, the child's error alone and exits 1.
- `serve`, `packs`, `conversations` and the `import` rollback still register the signals themselves, apart from the root context. While one of them holds its handler, a second Ctrl-C does not end the process, as before.

**Revisit when:** every command arms, a command needs to finish work after Ctrl-C that takes more than a moment, or `noctx` and `contextcheck` are turned on.

## 036: A command finds its project in the working directory, and only pinned files change it

2026-12-10 · [#5109](https://github.com/Chemaclass/agnostic-ai/issues/5109)

A command reads its project from the process working directory. A run does not carry its project folder as a value. Only the files pinned in `internal/cli/working_directory_test.go` may change the working directory: 17 calls to `os.Chdir` in 7 files of `internal/cli` (the guard and worktree refresh hooks, the import preview, `project --against`, `sync --against`, `--dir` of `serve`, `view` and `mcp tools`, the version mismatch menu, which enters the project through the same call in `view.go`, and the installed comparison). The test fails on a new call to `os.Chdir`, or a directory change through `syscall`, `golang.org/x/sys/unix` or `golang.org/x/sys/windows`, in any non-test file under `cmd/` or `internal/`, and on a pinned call that is gone, so the list shrinks with the code. No such call may be reachable from a `serve` request or while another run is live in the same process. Today the CLI runs one command per process, with one exception: `serve` runs a user-scope sync in process when a settings request asks for it, and a call graph at `c18151bb8` shows that run reaches no pinned call. `serve` changes directory only at start: it enters its `--dir` once, and the only other call it reaches returns at once for the root `"."`. A second project is a second process.

The `approvals` CLI resolves relative user source and Codex settings paths from the command's working directory. Permission hooks and companion approvals require an absolute user source to use the same policy from every project. On Windows, `C:profile` uses the run's directory when its drive is C. A path on another drive uses the working directory Windows keeps for that drive. A path such as `\profile` starts at the root of the run's drive.

The design to use when this reopens: an unexported base folder on `projectfs.Access`, set by one method. The zero value keeps meaning the working directory. Every path in memory, in a message, in JSON and in a ledger key stays relative to the project. Only the call that touches the file system joins the base, and an error from that call names the path as the caller spelled it. Opening joins without cleaning, so `link/../x` climbs from the link's target as the system does; comparing cleans. `gitquery.Query` resolves a relative folder against the same base. The adapter `Session` gets no new field, since it already carries the `Access`. No package variable and no `context.Value` carries the base.

**Why:** the base costs far more than it gives today. Measured at `bf43103cc` on 2026-12-10, on one macOS machine:

- A call graph of the program finds 1,800 call sites that resolve a path against the working directory. About 1,350 are project paths. `validate` alone reaches 279: 73 in `internal/cli` and 206 in the packages below it.
- Of the 1,204 sites the main project commands reach, 136 sit in a function that already holds a `projectfs.Access` or an adapter `Session`.
- `internal/cli` tests change directory 1,613 times in 375 files. About 2,500 lines in those files pass a relative path to a file helper.
- The 89 `validate` tests take 3.1 seconds in total under the race detector. More test shards bring the gate's time down for less.
- No caller needs two projects or two runs in one process.

**Accepted limits:** tests that enter a project folder stay serial. An import preview keeps its directory change into its copy. Some `serve` routes run outside the request lock and resolve `"."` on every request, so they depend on the server never changing directory after start. The pin test checks where a call sits, not who reaches it: a new handler that calls `inDir` with a path from the request passes it. A call graph at `c18151bb8` from the 42 HTTP handlers reaches only `inDir`, which returns at once for `"."`. The pin test reads the syntax, not the types: it misses a call through reflection or through a `*os.File`'s own `Chdir`, and no live server confirmed that no request reaches a pinned call.

**Revisit when:** a caller must hold two project folders in one process (`serve` hosting two scopes, a language server with several workspace folders, use as a library); a directory change would become reachable while another request or run is live; or local test shards stop scaling.

## 037: Built-in hooks keep using the config of a checkout around them

2026-12-14 · [#5319](https://github.com/Chemaclass/agnostic-ai/issues/5319), [#5323](https://github.com/Chemaclass/agnostic-ai/issues/5323)

`agnostic-ai project` does not leave one Git checkout to use the config of a checkout around it (#5293). The built-in hooks keep their search: `hook autosync`, `hook memory`, `hook guard` and `handoff list` use the nearest project config at or above their starting folder, with no stop at a Git root. A linked worktree, nested clone or submodule without its own config uses the checkout around it. The handoff hook scripts already stop at the Git root and stay as they are. The docs say this in one place: [How built-in hooks find the project](../site/content/docs/cli-reference/maintain.md#hook-project-search).

**Why:** giving the hooks the `project` rule costs more than it gives. One of the two options was built and measured on 2026-12-14:

- Giving all hooks the rule, measured: in a vendored clone the guard hook went silent, since it reads no host variable. `hook memory` printed nothing in a worktree whose config is untracked. `handoff list` lost the host's notes. The `shared-memory` and `handoff` skills tell the agent to climb to the nearest config with no stop at `.git`, so both skills would also need a change in the same PR. Otherwise the agent saves facts where the hook never loads them.
- Giving the rule to `hook autosync` only, not built: this stops the one hook that writes files. Guard, memory and handoff keep the outer checkout, so those three still differ from `project`. The owner chose to keep the search and document it instead.
- Keeping the search keeps memory and handoff notes visible in a worktree, and `memory.personal: repo` keeps working there.

**Accepted limits:**

- `hook autosync` can sync the checkout around a worktree that has no config of its own. It keeps files edited since the last sync.
- `agnostic-ai project` and `agnostic-ai project -- hook autosync` answer differently from the same folder: the first fails and names the folder, the second syncs the outer checkout and exits 0.
- No host that sets a project-directory variable was run live. The claim about them comes from `hookProjectDirEnv`.

**Revisit when:** a user loses files or sees a wrong sync because a worktree used the outer config, `hook guard` starts to read a host's project-directory variable, or the `shared-memory` and `handoff` skills stop climbing past the Git root.

## 038: `serve` stays in `internal/cli`

2026-12-15 · [#5335](https://github.com/Chemaclass/agnostic-ai/issues/5335)

After the importers left `internal/cli` (#5066), the next candidate was `serve`. It stays in `internal/cli`. No further family is split out until a concrete cost shows.

**Why:** measured on `main` at `279b6b537` on 2026-12-15, by type-checking `internal/cli` on macOS:

- `serve` needs 188 names from the rest of `internal/cli` (335 uses), and the rest needs only 17 from `serve`. `cli` must import `serve` to register the command, so all 188 would move to leaf packages or behind an interface of about 15 to 20 methods. #5066 capped its interface at 12 methods and still exported 288 names.
- No small first slice removes most of the cost: the most used name has 13 uses, most have one or two.
- About 20 of the names are sync engine state and about 42 are project and layer loading, the core of the command.
- Only 52 of 672 `serve` tests could move as they are. #5066 did not shorten the `cli` test jobs, so a split would not either.
- For comparison, `packs` needs 54 names and `lint` 80. Neither is a cost that shows today.

**Accepted limits:** the counts are a floor, since names reached through an embedded field or an interface value are not seen. Linux and Windows were not checked.

**Revisit when:** `internal/cli` test jobs pass the CI shard limit with no cheaper shard split, or a caller outside the CLI needs the `serve` handlers as a library.

## 039: The list shows the plan-limit share Codex last recorded, with no account

2026-12-19 · [#5096](https://github.com/Chemaclass/agnostic-ai/issues/5096)

The conversations list shows one figure for the whole list: the share of the plan's usage limit Codex last recorded, such as `Codex plan 43% used`, with the window and reset time of the same record. Claude Code shows none.

- Codex writes `rate_limits.primary` (`used_percent`, `window_minutes`, `resets_at`) on its `token_count` events. On the machine checked for this change, Codex CLI 0.179.0 wrote a five-hour primary window and a seven-day secondary one; the issue's survey on 0.175.0 found a seven-day primary. Only the primary is shown, as the maintainer decided on 2026-12-17.
- The reading is the newest by record time among the listed Codex sessions written today and the five latest rollout files in Codex's session folders for today and yesterday. The folders are read too because the list leaves out runs a program started, such as `codex exec`, and on the machine checked every Codex run of the day was one. Five files, because a run that just started, or stopped before its first token count, holds no reading. Only the end of each file is read (512 KiB), and again only when its size or time changed.
- A share whose `resets_at` has passed is not shown: the window started again and the record no longer says how much of it is used.

**Why:** the limit is what a subscription user actually spends, and Codex is the only tool that writes it locally. The issue's survey found no plan-limit fields in Claude Code's transcripts; its documented status line has them, but only while it runs and opted in.

**Accepted limits:** no Codex record names the account (checked on 0.175.0 and 0.179.0, with one login each time), so with two Codex logins on one machine the figure is the share of whichever ran last, and the page says so. A session started two or more days ago that is not listed is not read. A Codex session that last wrote more than a day ago shows nothing even when its window has not reset.

**Revisit when:** a local Codex or Claude Code record carries a reliable account key, which allows one figure per account, or Claude Code writes its limit to a file.

## 040: The companion runs through XWayland on GNOME and Plasma

2026-12-24 · [#5481](https://github.com/Chemaclass/agnostic-ai/issues/5481)

On a Wayland session of GNOME or KDE Plasma, the companion asks GTK for X11 windows first. Without XWayland it starts as a Wayland app, and so it does on every other desktop. `GDK_BACKEND` in the environment wins.

**Why:** a floating circle has to keep its place, stay over other windows and leave the keyboard to the app in front. Wayland gives an app none of the three, and neither desktop offers an extension for it that GTK 4 can use on both. Measured in a virtual machine (GNOME 48.7, Plasma 6.3.6): native, the circle opened in the middle of the screen, went behind other windows and took the keyboard; through XWayland it did none of that.

- The choice is made with `gdk_set_allowed_backends`, not with `GDK_BACKEND`: a variable set by the companion would reach each browser and terminal it opens.
- Sway 1.10 stays native. It places X11 windows itself too, and at 200% it enlarges them, so the circle was pixelated.
- Shortcuts still come from the desktop: an X11 app sees no keys while a Wayland app has the keyboard.

**Accepted limits:** after a live change of the display scale the text is blurry until a restart. On GNOME, a shortcut held for longer than 0.3 seconds can cost the first space typed after it.

**Revisit when:** GNOME and Plasma both let a Wayland app place a window and keep it on top, or one of them drops XWayland.
