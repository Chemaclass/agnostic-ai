### General

- Keep `.agnostic-ai/local/` specs and `local/AGNOSTIC_AI.md` out of every file `gitignore.commit` keeps in Git, and list paths only they add in `.git/info/exclude`, so a sync with local overrides leaves `git status` clean. Ignored outputs still get them, and sync and `doctor` name each spec kept out (#4402).
