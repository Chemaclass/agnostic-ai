### General

- The web interface no longer shows every file as denied by a rule such as `**/secrets/**`. It read any rule ending in `**` and starting with a wildcard as covering all files.
- The file count beside a path rule includes a folder the rule names, such as `vendor/**` or `dist/**`, and ignores case as the rule does. Both showed 0 matches.
