### General

- In `yolo` mode, the approvals hook asks for a call that reads or writes a path the project's settings specs protect, with `decision: ask` or `deny`, for every tool. A shell command such as `go test -coverprofile generated/c.out` no longer gets approved into a protected folder. A settings spec or config that does not read makes every call ask (#4440).
