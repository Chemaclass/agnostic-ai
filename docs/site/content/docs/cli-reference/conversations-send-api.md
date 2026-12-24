+++
title = "Conversations send API"
description = "The local API route that types text into a conversation's input without pressing Enter."
weight = 46

[extra]
group = "Reference"
+++

# Conversations send API

## `POST /api/conversations/send` {#post-api-conversations-send}

Body: `{tool, id, text, html?}` with `Content-Type: application/json`, from the server's own origin, with the companion's secret or the key of a tab `view` opened ([who can change this](@/docs/approvals.md#who-can-change-this)).

Types `text` into a conversation's input, never pressing Enter, and returns `{sent, message}`. Sending from a script or any other headless caller is retired: only the companion or an unlocked `view` tab can send. A server with neither, such as a project server, one started with `--api-only`, or one on Windows, refuses every send and says it cannot type into sessions.

{% <details summary="Send details, which chats get no text, and status codes"> %}

- `sent` is true only when the text was typed into a live tab of a tab app.
- The conversation comes from the server's own scan, never from the request.
- Right before typing, the server checks that the session still runs and holds its terminal in front. An ended session is never resumed and typed into.
- `html`, the copied HTML, goes as Markdown instead when it holds links, tables, code blocks, headings or lists, and shows only words of `text`, in order. It keeps no attribute but short `http`, `https` and `mailto` link targets.
- The text keeps its newlines and tabs. Other control characters, escape sequences and bracketed paste markers are removed, and trailing newlines are trimmed.
- Every tab app but Terminal takes the text as one paste, so several lines never submit one by one. Terminal pastes the clipboard with Cmd+V. Only Markdown is put there first, and `message` says so; plain text that cleaning would change, such as a trailing newline, is not pasted.
- Never typed into: a Cursor session, which does not say when it waits; a working Codex session, which may drop the text; a session waiting for your answer, or in a state it does not report; a Codex thread shown by a client, which may have switched thread. Working Claude Code keeps the text.
- Anywhere else the server switches to the conversation as `POST /api/conversations/open` does, and `message` says to paste with Cmd+V, such as for editor terminals.
- macOS asks once for Automation access to each app. Terminal also needs [a permission to paste](@/docs/cli-reference/companion-list.md#send-copied-text).

| Status | Meaning |
|--------|---------|
| 200 `{sent, message}` | A send that typed, and one that did not. |
| 400 | An unknown tool or any other field. |
| 403 | No companion secret or session key, or another origin. Nothing is typed. |
| 404 | A conversation outside the list. |
| 413 | `text` is over 256 KB. |
{% </details> %}
