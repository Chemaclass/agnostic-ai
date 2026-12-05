### General

- `packs add` and `packs update` refuse a local pack that holds a named pipe, a socket or a device, or a link to one, and say which file it is. Before, they waited for good on a pipe and Ctrl-C did not stop them. `packs discover` and `packs check` use the same check (#4611).
