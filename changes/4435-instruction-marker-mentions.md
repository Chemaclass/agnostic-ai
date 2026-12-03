### General

- A generated-block marker named in `AGNOSTIC_AI.md`, a rule, or a code example no longer cuts the rest of the instructions from every tool. Sync strips a block only when its start and end markers stand on their own lines outside code, and notes a start marker that has no end instead of dropping the text after it. Import still drops a generated block whose markers are indented or whose end is missing, and notes a missing end (#4435).
