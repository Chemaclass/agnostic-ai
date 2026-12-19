### General

- The Conversations page of the web interface shows the share of the Codex plan's usage limit that Codex last recorded, today or yesterday, such as `Codex plan 43% used`, with the limit's window and reset time on hover. `GET /api/views/conversations` returns it as `planLimit` on the view. Codex does not record the account, so with two logins it is the share of the one that ran last (#5096).
