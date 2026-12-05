### General

#### Approvals

- `approvals.mode: yolo` now approves every call, one at a time, in every permission mode of the tool, including deletes, `git push`, network access and reads of credential files. Only your own rules still ask: `approvals.always-ask`, an ask rule in the tool's settings, and the project's protected paths, including a shell command that names one. In Claude Code the hook answers each question with its first option and approves leaving plan mode, so brief your agents to put the safe choice first. The log shows an answered question as `answered`. The menu row now reads **Approve every call for me** (#4624).
