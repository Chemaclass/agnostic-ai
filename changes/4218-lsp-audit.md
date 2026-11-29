### General

- `lsp` underlines a whole line for each lint finding: the line of the key the finding is about when the check knows it, and the first line otherwise. A hook with no `command` (LINT052) is marked on its `command:` key, or on the key written in its place, such as `run:`. Before, every finding covered only the first character of the file (#4218).
