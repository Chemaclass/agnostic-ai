### General

- A failed `import` no longer removes a spec folder that is a link to a missing folder, such as `.agnostic-ai/rules -> ../docs`. Before an import creates a folder it records the folders it will create, and it counted such a link as missing, so the rollback removed the link. Only a path with no entry at all now counts, and the rollback removes only real folders (#4716).
