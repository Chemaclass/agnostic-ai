### General

- A file or folder name a pack chooses is printed quoted when it holds a control character, such as an escape code, in the errors of `packs add` and `packs update` and in the `sync` report, so a pack can no longer retitle the terminal, clear it or fake output. The copy error names the file once, with the cause (#4613).
