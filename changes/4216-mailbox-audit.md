### General

- `mailbox show`, `list`, `claim`, `release`, `accept`, `decline` and `refs` start a refusal with what they did not do, such as `Not shown` or `Not claimed`, and their next step names a command to run. Before, every refusal started with `Not sent` and some gave advice for the companion window. The `(guard: ...)` part is unchanged.
- `mailbox show`, `done`, `accept` and `decline` say `th_nope is not a thread ID` for a thread ID with the wrong shape, and `accept` and `decline` say `--n starts at 1` for a lower number. Before, both said `The mailbox could not read the supplied fields`.
- `mailbox send` says `No message on standard input` for empty input and `The input is not a JSON object the mailbox can read` for invalid JSON or an array. Before, both were told to `Remove the other fields`.
