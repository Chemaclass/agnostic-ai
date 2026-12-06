### General

- `use <tool>` refuses a tool file linked outside the project, into a `.git` folder or to a file Git ignores, with the message `import <tool>` prints, before it changes the project: no config, target or spec is written. It used to name only `import failed for: <tool>`, or to import the rest and leave the linked file out without a word. `use --dry-run` stops the same way, also when the tool's instructions file is a link into `.git`, on a new project and for a tool already in targets (#4669).
