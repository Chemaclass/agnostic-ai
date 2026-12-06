### General

- `import --dry-run --diff` and `use --dry-run` hold a folder link of the project as a link in their copy, so each walk, link check and inside-the-project check answers as in the project: the plan holds what the real import writes, prints no text it does not read, and stops where it stops, for example at `.claude/rules`, `.cursor/rules`, `.clinerules` or a configured rules folder linked out of the project (#4597).
- The preview copies nothing behind a folder link no run writes through: it leads to the folder itself, so a link to a large folder, to `/dev/fd` or to a folder holding a pipe or a locked folder no longer slows or stops the preview. 20,000 files behind `sub -> private` took 9.2 s and now take 0.16 s (#4617). A link in a tool folder to a folder with a locked subfolder no longer stops `import claude --dry-run` (#4779).
- `import --dry-run` ends with the import's pipe refusal for a pipe in a skill folder linked out of the project (#4806).
- No preview write may leave the preview's temporary folder, whatever link it follows.
- `import --dry-run` and `init --from --dry-run` no longer fill the built-ins cache in your user folder.
