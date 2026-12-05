### General

#### Permissions, Git and local files

- The approvals hook no longer reads every project config up the folder tree, or the tool's settings files, on a prompt in `ask` or `review` when no open companion can answer it, since neither can change the answer. In `review` the hook's own work drops from about 4.4 ms to well under 1 ms per prompt (#4632).
