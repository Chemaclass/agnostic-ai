### General

- `doctor` and the commands that ask Git about ignored files no longer wait on Git when `.gitignore` or `.git/info/exclude` is a pipe: `doctor` says which file Git cannot read, and the others stop before Git starts, instead of waiting 30 seconds or for good (#4749).
