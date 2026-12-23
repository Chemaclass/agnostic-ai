---
name: cloud-handoff
description: Push the current task to a branch and continue it in a cloud session. Use when asked to "send this to a remote agent", to "run it in the cloud", or when the user is "closing my laptop".
---

# cloud-handoff

Send the current task to a cloud session that goes on without this computer. Push the work first, then write down the goal, then launch. Claude Code can upload local files and history when the GitHub App is missing, so launch it only from the clean snapshot below.

## When

- Only when the user asks, or agrees after you offer. Never at session start, at session end, or on your own: it pushes code and starts paid work in the cloud.
- To pass the task to the next local agent instead, with no push and no network call, use the `handoff` skill if it is installed.

## Preflight

Check each of these before you change anything. If one fails, stop and say which one and what the user can do.

1. `git rev-parse --is-inside-work-tree` prints `true`. Otherwise there is nothing to push.
2. `git remote get-url origin >/dev/null` succeeds. Without a remote the cloud cannot clone the work. Keep the URL out of the output.
3. `command -v` finds the launch command of the row you will use in the Launch table below.
4. For Codex, run the help check below. It must pass before reading or requesting an environment id or making any Git changes.
5. The row's other needs are met: a terminal wrapper for the Claude Code launch, a Codex environment id (saved in `agnostic-ai.codex-cloud-env` or given by the user in this session, as the Codex section says), or a `gh` sign-in for GitHub Copilot (`gh auth status >/dev/null 2>&1` succeeds).
6. The push and the launch need network access. In a sandbox without it, ask the user to allow it, or give them the lines to run, and stop.

For Codex, check that the installed CLI can select the saved environment and the pushed branch. The help command runs locally and submits no task. Stop if it fails and offer the local handoff.

```bash
if ! codex_handoff_help=$(codex cloud exec --help 2>&1) ||
   ! printf '%s\n' "$codex_handoff_help" | grep -Eq '^[[:space:]]+--env([[:space:]]|$)' ||
   ! printf '%s\n' "$codex_handoff_help" | grep -Eq '^[[:space:]]+--branch([[:space:]]|$)'; then
  printf '%s\n' 'This Codex CLI cannot start a branch-specific cloud handoff. Use the handoff skill to leave the work local.' >&2
  exit 1
fi
```

Codex 0.175.0 removed the legacy launch command. The new `codex exec --cloud --env` selects an environment and offers no branch option. Stop here on that CLI, before creating a branch, staging, committing, or pushing. [Codex 0.175.0 release notes](https://github.com/openai/codex/releases/tag/rust-v0.175.0).

## Branch, commit, push

1. Never push to the default branch (the one `git symbolic-ref --short refs/remotes/origin/HEAD` names, else `main` or `master`). On the default branch or a detached HEAD, create a new branch first, such as `cloud/<short-task-slug>`, and name it in your reply.
2. Show `git status --short`. Stage only the files of this task, by path. Never stage a `.env` file, a key or certificate file, or anything else that looks like a secret; leave it out and say so.
3. Commit with a short message that names the task. If the commit fails, for example a hook or signing fails, stop and show its output. Do not skip the hook. Do not change Git settings, such as signing, to get the commit through.
4. Immediately before the push, record the branch from `git symbolic-ref --quiet --short HEAD` and its exact commit from `git rev-parse "<recorded-branch>"`. Use `git push -u origin <branch>` with that recorded branch. If it fails, stop and show the error. Never force-push.
5. After the push succeeds, keep those recorded values. Set and export `CLOUD_BRANCH` and `CLOUD_COMMIT` to them in the launch shell. Do not replace them with a later local HEAD. Include the commit in the prompt's Branch section.

## Write the prompt

The prompt is all the cloud session knows. Write it like this:

```markdown
<The goal, as one plain sentence.> [<branch>]

## Done
## Next step
## Agent and limits
## Branch
## Verify
```

- First line: the goal in one plain sentence, with the branch name at the end in brackets. Some tools use it to make the session title.
- **Done**: what this session finished, with paths relative to the project root.
- **Next step**: the first thing to do, then what remains.
- **Agent and limits**: when the next step calls for a named agent or skill, describe its job in ordinary words. Include any required independence, tool and path restrictions, and approval requirements. Name the relevant project instructions or skill paths if they exist at the pushed commit. Keep personal paths, chat history and secrets out of the prompt.
- Tell the receiver to check its available agents, skills and tool permissions after setup. A different agent name is fine if its role and enforced restrictions match. If delegation is optional, the receiver can do the step itself under the same restrictions. If a required reviewer, skill or restriction is unavailable, stop before that step and report the gap. A prompt cannot enforce a tool restriction.
- **Branch**: the pushed branch, that the work is committed on it, and that any pull request targets this branch, not the default branch. For Claude Code, always add this line, because you cannot know before the launch whether the session starts from GitHub: "If this checkout has no `origin` remote, work from the commit checked out at the start, do not push, and put the full diff of your changes against that starting commit in your final message." Leave it out for Codex and Copilot.
- **Verify**: give the exact check command, its working directory and the expected result. Ask for the diff or commit and the check result, or the first blocker.
- Keep it under 60 lines. Never write secrets, tokens, or `.env` values.
- Write it to a file through a quoted heredoc, so the shell expands nothing in it, then read the file into a variable. Keep the heredoc outside `$( )`: an older bash, such as macOS `/bin/bash` and `/bin/sh`, breaks on quotes and parentheses there. Set it and launch in one shell command: a variable does not survive to the next tool call, and the launch refuses an empty prompt. The file stays in the temp folder, which the system clears.

```bash
f=$(mktemp)
cat >"$f" <<'PROMPT'
Finish the parser error messages. [cloud/parser-errors]

## Done
The parser now reports the input line for an empty value.

## Next step
Review the change independently and return findings with file paths.

## Agent and limits
Use an independent reviewer with read-only tools. No edits, commits or pushes.
If no such reviewer is available, report that the review is pending.

## Branch
The work is committed on cloud/parser-errors at <recorded commit>.
If this checkout has no `origin` remote, work from the commit checked out at
the start, do not push, and put the full diff of your changes against that
starting commit in your final message.

## Verify
From the repo root, run `go test ./parser` if permitted. Return its result
or the reason the check could not run.
PROMPT
CLOUD_PROMPT=$(cat "$f")
export CLOUD_PROMPT
[ -n "$CLOUD_PROMPT" ] || exit 1
```

## Launch

Use the row for the tool this session runs in. Use another row only when the user names that tool. Use the GitHub Copilot row when this session runs in Copilot, such as VS Code or Copilot CLI, or when the user names Copilot. Copilot's cloud agent is where such a task goes; never launch another task from inside a cloud session.

| Tool | Launch | Needs |
|---|---|---|
| Claude Code | `claude --cloud "$CLOUD_PROMPT"`, wrapped in a terminal as shown below | A claude.ai sign-in, and `script` on macOS or Linux. `--environment <id>` only for a self-hosted environment. |
| Codex (legacy CLI) | `codex cloud exec --env "<id>" --branch "$CLOUD_BRANCH" -`, with the prompt on standard input | A passing launch preflight and an environment id for this repository. |
| GitHub Copilot | `gh agent-task create -F - --base "$CLOUD_BRANCH"`, with the prompt on standard input as shown below | `gh` 2.80 or newer, signed in (`gh auth login`), and Copilot coding agent enabled for the repository. The subcommand is marked preview. |
| Any other tool | none | Falls back to a local handoff note. |

### Claude Code

Prepare a disposable snapshot before invoking Claude Code. A missing GitHub App can make the CLI upload local files and branch history. Never launch from the current checkout, even when its ordinary status looks clean. The shallow remote clone excludes other local branches, earlier commits and uncommitted files. `--no-local` also makes depth apply to relative paths and file remotes.

Run the prompt lines, this preparation and the terminal wrapper in one shell command, using the recorded branch and commit whose push succeeded. Any failure stops the launch. Refuse a URL with embedded credentials before cloning: Git would otherwise expose them in process arguments and save them in the clone's configuration. Do not print remote URLs or credentials, copy credential files, or change authentication settings. The clone uses the user's existing Git authentication.

```bash
[ -n "${CLOUD_BRANCH:-}" ] && [ -n "${CLOUD_COMMIT:-}" ] || exit 1
CLOUD_SOURCE=$(git rev-parse --show-toplevel) || exit 1
CLOUD_ORIGIN=$(git remote get-url origin) || exit 1
cloud_url_credentials=no
case "$CLOUD_ORIGIN" in
  *://*)
    cloud_scheme=${CLOUD_ORIGIN%%://*}
    case "$cloud_scheme" in
      ""|[!A-Za-z]*|*[!A-Za-z0-9+.-]*) ;;
      *)
        case "$CLOUD_ORIGIN" in *\?*|*\#*) cloud_url_credentials=yes ;; esac
        cloud_authority=${CLOUD_ORIGIN#*://}
        cloud_authority=${cloud_authority%%/*}
        case "$cloud_authority" in
          *@*)
            cloud_userinfo=${cloud_authority%@*}
            case "$CLOUD_ORIGIN" in
              [sS][sS][hH]://*|git+ssh://*|ssh+git://*)
                case "$cloud_userinfo" in *:*) cloud_url_credentials=yes ;; esac ;;
              *) cloud_url_credentials=yes ;;
            esac ;;
        esac ;;
    esac ;;
esac
[ "$cloud_url_credentials" = no ] || { echo 'Origin URL can carry credentials. Use a credential helper or an SSH remote, then ask again.' >&2; exit 1; }
CLOUD_SCRATCH=$(mktemp -d) || exit 1
echo "Snapshot folder: $CLOUD_SCRATCH"
git rev-parse --local-env-vars >"$CLOUD_SCRATCH/git-env" || exit 1
while IFS= read -r cloud_git_name; do unset "$cloud_git_name"; done <"$CLOUD_SCRATCH/git-env"
cd "$CLOUD_SOURCE" || exit 1
git clone --quiet --no-local --depth 1 --single-branch --no-tags --no-recurse-submodules --branch "$CLOUD_BRANCH" -- "$CLOUD_ORIGIN" "$CLOUD_SCRATCH/repo" >/dev/null 2>&1 || { echo 'Could not prepare the pushed snapshot.' >&2; exit 1; }
cd "$CLOUD_SCRATCH/repo" || exit 1
[ "$(git symbolic-ref --quiet --short HEAD)" = "$CLOUD_BRANCH" ] && [ "$(git rev-parse HEAD)" = "$CLOUD_COMMIT" ] || { echo 'The snapshot does not match the pushed branch and commit.' >&2; exit 1; }
cloud_status=$(git status --porcelain=v1 --untracked-files=all --ignored) || exit 1
[ -z "$cloud_status" ] || { echo 'The snapshot has local files or changes.' >&2; exit 1; }
```

`claude --cloud` refuses to run without a terminal (`Error: --cloud requires an interactive terminal.`), and a shell tool has none. Give it one with `script`, write its output to a file, wait for the `View: ` line, an error or a question, then kill it: after printing that line it keeps running. Feed it from `sleep`, so its input stays open and sends nothing; `</dev/null` would send it an end of input at once.

On macOS, after the prompt and snapshot preparation above:

```bash
log=$(mktemp)
cloud_question='Trust.*this.*folder.*\?|Upload.*this.*repository.*to.*Anthropic|Choose.*the.*text.*style'
sleep 150 | script -q /dev/null claude --cloud "$CLOUD_PROMPT" >"$log" 2>&1 &
pid=$!
for _ in $(seq 60); do grep -qE "View: |Error|$cloud_question" "$log" && break; sleep 2; done
sleep 2; kill "$pid" 2>/dev/null; pkill -P $$ -f '^sleep 150$'
cat "$log"
if grep -qE "$cloud_question" "$log" && ! grep -q 'View: ' "$log"; then
  printf '%s' "$CLOUD_PROMPT" >"$CLOUD_SCRATCH/prompt.md"
  cloud_profile=
  [ -z "${CLAUDE_CONFIG_DIR:-}" ] || cloud_profile="CLAUDE_CONFIG_DIR=\"$CLAUDE_CONFIG_DIR\" "
  printf '\nNo cloud session started: Claude Code asked a question. The user runs this in their own terminal:\ncd "%s/repo" && %sclaude --cloud "$(cat ../prompt.md)"\n' "$CLOUD_SCRATCH" "$cloud_profile"
fi
```

Run these lines at the top level of the shell command, not inside `( )`: the `pkill` line stops the input `sleep` through this shell's process id.

On Linux, start it with `sleep 150 | script -q -c 'claude --cloud "$CLOUD_PROMPT"' /dev/null >"$log" 2>&1 &` instead; the rest is the same. It reads the exported variable.

On success the output holds three lines: `Created cloud session: <title>`, `View: https://claude.ai/code/session_<id>?...`, and `Resume with: claude --teleport session_<id>`. The output may also hold terminal escape codes; read past them.

Claude Code asks before it starts in a folder it has not seen, and the snapshot is a new folder each time. Expect `Trust this folder?`, then `Upload this repository to Anthropic?` when it cannot start from GitHub. An unfinished first start shows the text style screen. Nobody can answer here, so the lines above stop, save the prompt beside the snapshot and print one command for the user. Keep the `.*` in the pattern: Claude Code moves the cursor between these words and prints no spaces.

When the launch printed a command for the user, keep the temporary snapshot directory: the command runs from it. Otherwise, read the output first, then remove only that directory, including its `git-env` file, in a separate command. Never put the removal in the launch command. Use the exact path from the `Snapshot folder:` line, never `CLOUD_SCRATCH`, which is empty in a new command. First print its resolved absolute path and confirm it is the directory this preparation created. A failed preparation may also leave that directory behind. Never remove the original checkout.

Without `script`, such as on Windows, do not launch. Show the user the prompt and the recorded branch and commit. Before any clone, have them inspect the origin URL without displaying it. Refuse HTTP(S) userinfo, any URI username with a password, and URLs with a query or fragment. Apply URL checks only to origins with a URI scheme followed by `://`; literal local filenames may contain `?` or `#`. Ordinary username-only SSH URLs and `git@host:path` remotes are allowed. On refusal, stop and ask them to use a credential helper or an SSH remote.

After that check, have them create a fresh temporary folder and clone origin there with `git clone --no-local --depth 1 --single-branch --no-tags --no-recurse-submodules --branch "<recorded-branch>" "<origin>" "<fresh-folder>/repo"`, using their existing Git authentication. Clear repository-scoped variables named by `git rev-parse --local-env-vars` before cloning. From the new clone, require `git symbolic-ref --quiet --short HEAD` and `git rev-parse HEAD` to match the recorded values, and `git status --porcelain=v1 --untracked-files=all --ignored` to succeed with no output. Any error, mismatch or local file stops the launch. Only then may they run `claude --cloud "<prompt>"` in their own terminal. Never run that line from the original checkout. Remove only their recorded temporary snapshot folder once the local launch process has stopped.

### Codex

Use this path only after the Codex preflight passed. The command reads the prompt from standard input when the prompt argument is `-`. Use the recorded branch and commit from the successful push. Put the recorded commit in the prompt as shown above.

```bash
[ -n "${CLOUD_BRANCH:-}" ] && [ -n "${CLOUD_COMMIT:-}" ] || exit 1
printf '%s\n' "$CLOUD_PROMPT" | codex cloud exec --env "<id>" --branch "$CLOUD_BRANCH" -
```

It prints one line on success: the task URL, `https://chatgpt.com/codex/tasks/<task_id>`.

Find the environment id during preflight, before any Git changes:

1. Run `git config --get agnostic-ai.codex-cloud-env`. It also reads the global and system Git config. If it prints a value, check it against `^[A-Za-z0-9_-]+$` before any use, such as with `printf '%s\n' "$id" | grep -Eqx '[A-Za-z0-9_-]+'`. If it does not match, say the saved Codex environment id is invalid, show how to clear it (below), and stop. Do not put it in a command. If it matches, use it, and name it in your reply, such as "Using the saved Codex environment <id>."
2. If it prints nothing and the user has not given an id in this session, ask the user for it and stop. Tell them they can find or create it at chatgpt.com/codex/settings/environments.

After a launch with an id the user gave succeeds, offer to remember it for this checkout with `git config --local agnostic-ai.codex-cloud-env "<id>"`. Run that only after the user agrees. The id is not a secret; it stays in the checkout's local Git config and never reaches a commit.

### GitHub Copilot

The command reads the task from standard input when the file is `-`, aims the pull request at the base branch, and needs no terminal. It is marked preview. `gh` picks the repository from this checkout's remotes. With more than one remote, run `gh repo set-default --view` first, and stop if it does not name the repository that origin points to. Do not add `-R` on your own. After the prompt lines above:

```bash
printf '%s\n' "$CLOUD_PROMPT" | gh agent-task create -F - --base "$CLOUD_BRANCH"
```

What it prints on success was not verified. Show gh's output. Take the task or pull request URL from it if it holds one. If it holds none, tell the user to find the task with `gh agent-task list`.

## After

This section is for a launch that started a session. After a question, an error or a refusal there is no link, no `--teleport` command and no Cloud row: follow "When it refuses".

- Start your last reply with one line that holds the session URL or id from the output, such as "Sent to the cloud: <url>". The user finds the cloud session from this line.
- Say that the cloud session starts from the pushed branch. A Claude Code session puts its work on a new branch of its own, so the user's branch stays theirs; a Codex task returns its work as a diff to apply; a Copilot task returns its work as a pull request against the pushed branch.
- For Claude Code, give `claude --teleport session_<id>` to bring the work back.
- When the user says they accepted the upload question, say this in place of the two lines above: the session started from a copy of the branch's files, it cannot push, and `--teleport` returns the conversation but not the commit. The diff is in the session's final message.
- For Codex, tell the user to open the saved task URL and review the returned changes. If `codex cloud diff --help` and `codex cloud apply --help` still succeed on their CLI, give `codex cloud diff <url>` and `codex cloud apply <url>` as terminal options.
- For Copilot, `gh agent-task list` finds the task and `gh agent-task view <session-id or pull-request-url>` follows it. The work arrives by reviewing and merging that pull request.
- For Claude Code and Codex, say the session shows under Cloud in the companion within about a minute, when the companion lists cloud sessions. A Copilot task shows as a pull request and in `gh agent-task list`.

## When it refuses

- Show the tool's message. Do not work around it: no other launch method, no retry with other flags.
- `No cloud session started: Claude Code asked a question.`: start the reply with that and name the question. Next explain `Upload this repository to Anthropic?`, whether Claude Code has asked it or may ask it next: it means that the session cannot start from GitHub. A session started from an upload cannot push, and `--teleport` returns the conversation but not the commit. Offer two ways, in this order: give the Claude GitHub App (https://github.com/apps/claude) access to this repository before running the command, and if the question still shows, answer no, fix the access and run the same command again; or accept the upload and take the diff from the session's final message. Then give the printed command exactly as printed. The user runs it in their own terminal, answers there and waits for the `View: ` line. Never answer the question yourself, do not change Claude Code's config file, such as `~/.claude.json`, and do not launch again. Never offer a launch from the original checkout. Name the `Snapshot folder:` path, which the user can delete after the `View: ` line.
- `Cloud sessions need a claude.ai sign-in.` or `Not signed in.`: the user signs in (`claude auth login` or `codex login`) and asks again.
- `no cloud environments are available for this workspace`: the user has no Codex environment yet; point to chatgpt.com/codex/settings/environments.
- ``environment '<id>' not found; run `codex cloud` to list available environments``: the id is wrong. If it came from `agnostic-ai.codex-cloud-env`, say the saved id is stale and show how to clear it: `git config --local --unset agnostic-ai.codex-cloud-env` (`--global` in place of `--local` if it was saved there). Do not clear it yourself. Ask the user for a new id and stop.
- `gh` says it is not signed in, or asks for `gh auth login`: the user runs `gh auth login` and asks again.
- `gh` says Copilot coding agent is not enabled or not available for this repository or account: show the message. The user, or an administrator of the repository or organization, enables it in GitHub; there is no other way from here.
- `gh` does not know the `agent-task` command: the installed `gh` is older than 2.80; the user updates it and asks again.
- A line starting `Branch <name> is not on GitHub`: the session started from older work. Say so; the push did not reach the remote the cloud reads.
- No row for this tool: say there is no cloud launch for it. Offer a local handoff note through the `handoff` skill if it is installed.
