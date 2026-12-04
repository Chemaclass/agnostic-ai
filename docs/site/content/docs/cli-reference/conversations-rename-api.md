+++
title = "Conversations rename API"
description = "The local API route that renames a conversation in its own tool and saves the name for every server."
weight = 46

[extra]
group = "Reference"
+++

# Conversations rename API

## `POST /api/conversations/rename` {#post-api-conversations-rename}

Body: `{tool, id, title}` with `Content-Type: application/json`, from the server's own origin.

Renames a conversation in its own tool first, then saves the name for every server that shares the marks file.

{% <details summary="Rename details and status codes"> %}

- Renames the conversation in its own tool first, before it replies. See [the companion's Rename](@/docs/cli-reference/companion.md) for how each tool takes the name. Claude app chats, Cowork tasks and Codex cloud threads cannot be renamed yet.
- Only once the tool has the name does it save `title` as the conversation's name in the marks file. Every server that shares the file shows it and finds it in a search. A name the tool did not take is not saved.
- The name stays after new messages. It leaves the seen, completed and hidden marks as they were.
- Spaces and line breaks are joined into one line.
- A running session's tab takes the name as its title: Terminal, Ghostty, WezTerm or kitty on macOS, and WezTerm, kitty or Konsole on Linux. The 204 response does not wait for the tab. A tab that cannot be named keeps its title. The name stays on the tab after the session ends, and names the whole tab when it holds split panes. iTerm names the pane.
- A chat running directly in a single-pane tab can follow an explicit tab rename. Each list request looks at the tabs after it replies, so the new name shows on a later request. [Supported terminals](@/docs/cli-reference/companion-tab-rename.md)

| Status | Meaning |
|--------|---------|
| 204 | The tool and the marks file both have the name. |
| 404 | A conversation outside the list. |
| 400 | An empty name, a name longer than 120 characters, a name that may hold a credential, or any other field. |
| 409 | Another rename of the same conversation runs, on this server or another one that shares the marks file. Nothing changes. |
| 501 | This kind of conversation cannot be renamed yet. |
| 503 | The program the tool needs is not installed, such as `codex` or `sqlite3`. |
| 403 | The tool's sign-in is missing or expired. Or, for a Claude Code cloud session or a ChatGPT chat, the request carries neither the companion's secret nor a tab's [session key](@/docs/approvals.md#who-can-change-this). Nothing changes. |
| 409 | A running program holds the conversation and would write the old name back. |
| 502 | The tool refused the name, did not answer in time, or keeps the conversation in a way this version does not know. |

When the tool does not take the name, the reply is `{"error": "..."}` with a sentence for the person that names the tool and what to do. What the tool said goes to the server's standard error only.
{% </details> %}
