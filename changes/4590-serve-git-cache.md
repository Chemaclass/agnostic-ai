### General

- A running `serve` reads Git again for each request, so a pull, a `git add` or an edit of `.gitignore` made after a request shows in the next one, and a tracked link to an ignored file is refused without a restart (#4590).
