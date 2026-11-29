### General

- `validate` no longer takes `--fix`. No check ever produced an issue it could repair, so it printed `fixed 0 issues.` on every project. A script that passes the flag now gets `unknown flag: --fix`.
- `validate` fails on a spec whose frontmatter opens with `---` and never closes, and names the file. Before, it passed and only `lint` reported it, as LINT006.
- `validate` prints one line on a clean run, such as `loaded 1 spec. ok.`, and nothing under `--quiet`. A failing run states the issue count once and ends with `validate failed`. Before, it printed `loaded 1 entries.` with no verdict and repeated the count on stderr.
