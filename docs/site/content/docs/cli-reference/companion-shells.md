+++
title = "Stop a forgotten shell"
description = "Stop a forgotten Claude Code background shell from the Companion list, or keep it running."
weight = 47

[extra]
group = "Reference"
+++

# Stop a forgotten shell

The [Companion list](@/docs/cli-reference/companion-list.md) can warn about Claude Code background shells that keep running after the work is done.

On macOS and Linux, a local Claude Code row can warn about a background shell that is still running. Each warning shows the subagent that started it when known, how long it has run, then the command, cut in the middle so two commands that differ only at the end still read apart. The server masks passwords passed in [known ways](@/docs/cli-reference/conversations-shell-api.md), but may miss some. A command the server hid, or two that still read the same, add the process ID, as in "Command hidden · pid 14476". Hover the line for the whole command, the start time, the process ID and the number of processes. A shell that is the only work left puts the chat in **Needs you**. Elsewhere, as under **Working**, a line such as "2 shells are still running" comes first.

Each warning line has these buttons, for Claude Code on macOS and Linux:

- **Stop** asks before it stops that shell.
- **Keep running** says you meant to leave the shell running.
- **Keep until it ends** shows once a shell you kept asks again. It stops asking about that shell while it runs.

To stop a shell:

1. Choose **Stop** on its line. You can also right-click the row and choose **Stop shell…**, then pick the shell when there is more than one.
2. Review the command, run time and number of processes in its group. While the agent is still working, the question says it may need this shell. Choose **Stop shell** to stop that group. The Claude Code session stays open.
3. The line reads "Stopping the shell…", then says whether the shell stopped. If the shell changed, choose it again from the refreshed list. If processes left the group and are still running, the result names their process IDs.

**Keep running** takes the chat out of Needs you and out of the circle's count. Its line turns grey and says when it asks again, and **Stop** stays on it. The first wait is 30 minutes. Each further **Keep running** on the same shell doubles it, up to 4 hours: 30 minutes, 1 hour, 2 hours, then 4 hours each time. The companion saves the choice in its settings, so it lasts across a restart.

- The choice follows the shell, not the chat. If the agent works again and then stops, the shell still waits for its time.
- A shell with a new process ID or start time asks on its own, even when another shell of the same chat is kept.
- A kept shell does not bring a hidden circle back.
- To be asked now, right-click the row and choose **Ask about this shell again**.

For a shell meant to run all day, such as a dev server, choose **Keep until it ends**, or right-click the row and choose **Keep shell until it ends**. The line turns grey and reads "Kept running until it ends", with **Stop** on it. The companion stops asking while the shell's process runs, and forgets the choice once that process ends. It checks every 10 minutes on macOS and Linux. On other systems the choice lasts until the shell leaves the chat or you choose **Ask about this shell again**.

Warnings start after 30 minutes by default. To change the time or turn off the warnings and action, set [`conversations.stuckShellAfter`](@/docs/global-configuration-reference.md#global-conversations).
