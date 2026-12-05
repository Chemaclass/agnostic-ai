### General

- A failed `import` no longer removes a link to a missing folder inside a local spec's shared folder, such as `.agnostic-ai/skills/team/refs` when `.agnostic-ai/local/` declares a skill named `team`. The guard that keeps local specs out of the shared source counted such a link as a folder the run would create and removed it when it put things back. Only a path with no entry at all now counts, and only a real folder is removed. A link to a missing file there stops the import instead of being removed (#4738).
