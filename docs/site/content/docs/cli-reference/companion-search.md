+++
title = "Find a chat by pull request or branch"
description = "Use Companion search to find the conversations that discussed a change."
weight = 47

[extra]
group = "Reference"
+++

# Find a chat by pull request or branch

Open the [Companion list](@/docs/cli-reference/companion-list.md) and use the search box.

Paste a GitHub pull request link or enter `example/shop#42`. To find an exact branch name, type `branch:fix/checkout`. Branch names are case-sensitive.

**Recorded branch** is the branch saved with the chat. **Pull request mentioned** and **Branch mentioned** mean the reference appeared in the title or a message. Several chats can discuss the same change. Check the title and status, then press Tab to focus a result and Enter to open it.

These searches check current rows and recent local Codex and Claude Code messages. They skip tool output and withheld messages. Older references can fall outside the search limits below. No GitHub connection is needed.

## Search limits and API results

For a GitHub pull request URL or `owner/repo#42` (encode `#` as `%23`), the repository comparison ignores case and the number must match exactly. For `branch:fix/checkout`, the name must match case exactly. Each result includes `searchMatch` with `branch` for the recorded branch, or `prMention` or `branchMention` for a title or message.

These queries also check up to 64 recent unmatched local chats per tool. Claude Code reads the last 256 KiB per chat. Codex checks the last 512 items for up to eight candidate messages of at most 16,384 characters each. Earlier text stays local. If history is unavailable, the current rows still count.
