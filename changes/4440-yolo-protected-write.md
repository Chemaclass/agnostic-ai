### General

- In `yolo` mode, the approvals hook asks for an edit of a path the project's settings specs protect, with `decision: ask` or `deny`, and for a shell command that names one, for every tool. A shell command such as `go test -coverprofile generated/c.out` no longer gets approved into a protected folder. A settings spec or config that does not read makes every call ask (#4440).
