### General

- `revert` refuses to restore or remove through an output that is a link, or sits under a folder that is a link, leading outside the project or into a `.git` folder, and refuses a `.bak` that is a link leaving the project or not a regular file; it names the path or where the link leads, still reverts every other file, and exits with an error (#4436).
- On Windows, the link check behind `sync` and `revert` now follows a folder junction too, so a junction leading outside the project or into a `.git` folder is refused like a symbolic link (#4436).
