### General

- `import --dry-run --diff` no longer hangs on a link to a named pipe, and no longer stops on a link to a socket or a device, when the import does not read it. The preview copy never opens a pipe, socket or device (#4616).
