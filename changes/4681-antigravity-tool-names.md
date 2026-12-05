### By tool

#### Antigravity

- `hook run` simulates `--edit` with Antigravity's current tools, `write_file` (`Path`, `Content`, `Overwrite`, `Append`) and `edit_file` (`Path`, `Target`, `Replacement`), and `run_command` no longer gets `Cwd`. A matcher for the retired `view_file`, `write_to_file` or `replace_file_content` no longer fires, because Antigravity does not rewrite them. Sync notes and the docs name `read_file`, `write_file` and `edit_file`, and a hook matcher that lists a retired name gets a note that it matches nothing (#4681).
