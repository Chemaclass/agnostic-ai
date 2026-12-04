### General

- `sync` and every other spec load stop on a spec file in the personal `.agnostic-ai/local/` folder that is a link leading outside the project, as they do for project specs, and name the link and where it leads, so no generated file receives the linked text. Git can track a file in that ignored folder, so a cloned repository could hold such a link. A personal spec linked inside the project still loads, and so do the files of a personal folder or source folder that is itself a link (#4472).
