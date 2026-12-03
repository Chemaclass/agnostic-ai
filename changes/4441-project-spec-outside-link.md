### General

- `sync` and every other spec load stop on a project or pack spec file that is a link leading outside the project, outside its source folder, or into a `.git` folder, and name the link and where it leads, so no generated file receives the linked text. A link inside the project, and a source or spec folder that is itself a link to a folder elsewhere, still load. A review `@path` line whose file links outside the project fails the same way. The personal `.agnostic-ai/local/` folder is not checked yet (#4441).
