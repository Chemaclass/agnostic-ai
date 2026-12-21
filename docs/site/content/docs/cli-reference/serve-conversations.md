+++
title = "Conversations page"
description = "Reopen, resume, pin, mark and find chats on the Conversations page of the web interface."
weight = 43

[extra]
group = "Reference"
+++

# Conversations page

The [web interface](@/docs/cli-reference/serve.md) lists your recent chats on this page.

The page the interface opens on. A static snapshot has no server to read chats, so it opens on **Context**.

| You want to | Do this |
|-------------|---------|
| Reopen a chat | Use the row's action. |
| Resume an ended chat by hand | **More actions**, then **Copy resume command**. |
| Resume a Claude Code cloud session in a terminal | **More actions**, then **Copy resume command**. |
| Rename or organize a chat | Open **More actions** for available actions. |
| Keep a chat at the top | Choose **Pin to top** in **More actions**. Choose **Unpin** to put it back in its state group. |
| Mark a group read or complete | Use **Mark all as read** in expanded **Needs you** or **Mark all complete** in **Active**. This applies to eligible chats in the loaded list that match your filters. |
| Find a chat | Search, or the tool filter beside it. |
| See older chats | Scroll to the end, or **Load the week before**. |
| See how many tokens a chat used today | Read the figure on its row, such as `12.4M tokens`. Hover it for new input, cache reads, cache writes and output. |
| See how much of your Codex plan's limit is used | Read the end of the list, such as `Codex plan 43% used`. Hover it for the limit's window and when it resets. |

{% <details summary="Details: order, loading, tabs, requirements"> %}
- It lists recent Claude Code, Codex and Cursor chats from each tool's own store.
- Search every conversation. Use **All**, **Local** and **Cloud** or a tool chip to narrow the list. A shared local chat appears under both Local and Cloud. With filters on, the match count covers the loaded weeks. You can still load older weeks when none of the loaded chats match.
- Chats appear under **Pinned**, **Needs you**, **Working**, **Active** and **Archived**. The order in Pinned follows when you pinned each chat. It uses the same pins as the Companion. Needs you puts permission requests first, then other waits and path conflicts, then unread replies. The summary count covers all weeks and tools. Archived starts collapsed.
- It loads the past week and every pinned, blocked or unread chat of any age. It loads the week before each time you scroll to the end, or with **Load the week before**.
- A chat started with [`conversations start`](@/docs/cli-reference/conversations.md#the-link-line) sits indented under the chat it came from while both are in the same group.
- A row's action reopens the chat where it lives: the Terminal, Ghostty, iTerm, WezTerm, kitty or Konsole tab that runs it, a new tab in the app it last ran in, the editor panel (after opening its folder there), the Cursor chat, or the desktop app. On macOS, a chat in the terminal of an editor or a JetBrains IDE such as PhpStorm names that app on its button, as in **Open in PhpStorm**, and brings forward the window that has its project open. When it cannot tell which of the IDE's open projects holds the chat's folder, only the IDE comes to the front. The terminal inside the window cannot be selected from outside.
- **Copy resume command** copies the command that resumes an ended chat in a terminal. A chat that still runs, or that you just opened from the page, has none, because that command would start a second copy.
- **Hide from agnostic-ai** removes an archived chat from the list and search until new activity. Its transcript stays in the tool. **Delete permanently…** removes an eligible transcript after confirmation. When a chat cannot be deleted from here, the row says why.
- If agnostic-ai cannot check whether a Claude Code terminal session is still running, it leaves the terminal alone and shows the command to run after the session ends.
- The first time, macOS asks to let agnostic-ai control each terminal app.
- Codex and Cursor chats need the `sqlite3` command. On Windows, `winget install SQLite.SQLite` installs it. The list says which chats are missing without it.
- Claude Code and Codex rows show the tokens the chat used since midnight, from the tool's own records; a Claude Code row includes its subagents. The end of the list shows the total for today, such as `12.4M tokens today`. Cache reads are most of a long chat's tokens. Other tools record none, and search results show no figures. The page gives no price: on a subscription a price would not match your bill.
- The end of the list also shows the share of your Codex plan's limit that Codex last recorded, today or yesterday, in any project, such as `Codex plan 43% used`, until the limit's window resets. Codex does not record which account a share belongs to, so with two Codex logins it is the share of the one that ran last. Claude Code records no share in its transcripts.
- In `review` and `yolo`, a permission prompt the approvals hook approved is not listed as waiting. See [approvals in the companion](@/docs/cli-reference/companion.md#approvals), and [`GET /api/views/approvals`](@/docs/cli-reference/serve-api.md#get-api-views-approvals) and [`POST /api/approvals/ask`](@/docs/cli-reference/serve-api.md#post-api-approvals-ask) for the routes.
- See [`/api/views/conversations`](@/docs/cli-reference/conversations-api.md#get-api-views-conversations).
{% </details> %}
