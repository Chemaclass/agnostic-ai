### General

- `mailbox show`, `list`, `claim`, `release`, `accept`, `decline` and `refs` start a refusal with what they did not do, such as `Not shown` or `Not claimed`, and their next step names a command to run. Before, every refusal started with `Not sent` and some gave advice for the companion window. The `(guard: ...)` part is unchanged.
- `mailbox show`, `done`, `accept` and `decline` say `That is not a thread ID` for a thread ID with the wrong shape, without printing the value, and `accept` and `decline` say `--n starts at 1` for a lower number, still with guard `format`. Before, both said `The mailbox could not read the supplied fields`.
- `mailbox send` says `No message on standard input` for empty input and `The input is not a JSON object the mailbox can read` for invalid JSON or an array. Before, both were told to `Remove the other fields`.
- `mailbox release` prints how many paths it released and where, such as `Released 1 path in /Users/you/Code/app.`, and `Released 0 paths: this session holds none of them.` when it held none. Before, it printed `Released.` in every case.
- A second `mailbox done` while the first waits for approval says `A done message for this thread already waits for approval.` Before, it said the thread was closing or closed while `mailbox show` still printed `"status": "open"`. The guard stays `closed`.
- `mailbox list --help` explains `cap` and `count`: a done message and a rejected message do not count toward the limit.
- `mailbox stats` rounds a fraction to three decimals in its plain output, such as `refusals.perSendAttempt: 0.81`. Before, it printed 16 digits. `--json` keeps every digit.
- `mailbox done`, `accept` and `decline` take the thread as an argument, as `mailbox show` does: `agnostic-ai mailbox done th_20261121_7f3a9c10`. `--thread <id>` still works.
- `mailbox decline --help` says what declining does, `mailbox list` has an example, `mailbox refs --help` says where its output goes, and every mailbox flag description starts with a capital letter.
