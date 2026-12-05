### General

#### Approvals

- In `yolo`, a Claude Code call that asks because of an ask rule in Claude Code's settings is logged as `tool-settings`, and one that asks because of a protected path from the project's settings specs as `protected-path`. Both were logged as `always-ask`, so the Companion row pointed at a list you may never have written. A match in your own `approvals.always-ask` list still shows `always-ask`, and the same calls still ask (#4660).
