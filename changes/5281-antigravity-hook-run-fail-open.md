### By tool

#### Antigravity

- `hook run` now reads a failed `PreToolUse` hook (non-zero exit, timeout, no start, invalid JSON, unlisted decision) and a reply without `decision` as `allow`, as Antigravity lets the tool run (#5281). A note says organization-required hooks stay fail-closed. A safety gate must exit 0 and print `{"decision": "deny"}`.
