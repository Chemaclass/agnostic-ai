### General

- `validate --fix` says it is deprecated and changes nothing. No check ever produced an issue it could repair, so it printed `fixed 0 issues.` on every project. The flag is still accepted, so a script that passes it keeps running.
- `validate` fails on a spec whose frontmatter opens with `---` and never closes, and names the file. Before, it passed and only `lint` reported it, as LINT006. Both commands now check each file of a spec that a `local/` file extends, and name the file with the unclosed header.
- `lint` no longer reports LINT006 for a spec whose closed header sets no field and whose body starts with a `---` divider, or for a body that starts with a longer divider such as `----`. Both commands report a header whose only closing line has text after the dashes, such as `---suffix`.
- `validate` prints one line on a clean run, such as `loaded 1 spec. ok.`, and nothing under `--quiet`. A failing run states the issue count once and ends with `validate failed`. Before, it printed `loaded 1 entries.` with no verdict and repeated the count on stderr.
- `validate` names the first 5 supported events for an unknown hook event when there are more, then says how many are left. Rerun with `-v` for all of them. Before, three enabled tools made one line of about 900 characters with 58 names.
