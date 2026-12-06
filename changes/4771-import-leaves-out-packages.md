### General

- `import` leaves out a `node_modules` folder inside native skill, rules, agents, commands, hook script and plugin folders, as the project walks already do, and the preview plans the same files. Before, the import copied installed packages into the specs while `import --dry-run` left them out, and a package README could make `import kimi` fail where its preview passed (#4771).
- `sync` and `use` leave a `node_modules` folder inside a spec skill out of the tool folders, as `use --dry-run` already planned (#4777).
