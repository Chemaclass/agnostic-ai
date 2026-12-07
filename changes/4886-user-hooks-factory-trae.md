### General

- `sync --scope user` leaves a hooks-only file it cannot parse alone (`hooks.json` for Cursor, Factory and Trae) when no hook spec targets that tool and sync wrote nothing there before, instead of stopping. A settings file that also holds hooks still stops the run (#4886).
- `sync --scope user` stops with an error, and leaves the file as it is, when a user hooks file holds `null`, an event whose hooks are not a list, or a `hooks` value that is not an object. It no longer crashes or overwrites them (#4886).

### By tool

#### Factory

- `sync --scope user` writes home hook specs to `~/.factory/hooks.json` and copies their scripts to `~/.factory/hooks/`. Entries already in the file stay (#4886).

#### Trae

- `sync --scope user` writes home hook specs to `~/.trae/hooks.json` and copies their scripts to `~/.trae/hooks/`. Entries already in the file stay (#4886).
- `sync --scope user` stops when `~/.trae/hooks.json` sets a `version` other than 1, the only one Trae supports, instead of rewriting it (#4886).
