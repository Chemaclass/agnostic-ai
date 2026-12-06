### General

- `import` leaves out a `node_modules` folder inside native skill, rules, agents, commands, hook script and plugin folders, as the project walks already do, and the preview plans the same files. Before, the import copied installed packages into the specs while `import --dry-run` left them out, and a package README could make `import kimi` fail where its preview passed (#4771).
- `sync` and `use` no longer read specs of any kind from a `node_modules` folder inside a spec folder, such as a spec skill's installed packages or a rule below `rules/node_modules/`, as `use --dry-run` already planned. A later sync removes the outputs it wrote from them (#4777).
