### General

- `sync` and `validate` take time in proportion to the length of a permission list, also when a target is switched off. A spec with 110,000 `allow` entries synced in over 40 s and now syncs in about 1 s (#4639).
