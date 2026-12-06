### General

- `import` leaves out a `node_modules` folder inside a native skill or rules folder, as the project walks already do, and the preview plans the same files. Before, the import copied the installed packages into the specs while `import --dry-run` left them out (#4771).
