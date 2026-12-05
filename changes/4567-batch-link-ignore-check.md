### General

- Sync asks Git once per repository whether it ignores the targets of linked spec files, instead of starting one Git process per link, so a project or installed pack with many linked files syncs faster. A project without links still starts no Git process for this check, and the refusal is unchanged (#4567).
