### General

- The Conversations page of the web interface shows the tokens each Claude Code and Codex chat used today, such as `12.4M tokens`, with new input, cache reads, cache writes and output on hover, and today's total at the end of the list. `GET /api/views/conversations` returns them as `tokensToday` on each row and `tokensTodayTotal` with `tokensSince` on the view. A Claude Code row counts its subagents (#4950).
