### General

- The web interface and `explain` hide a password passed as a plain argument when the client sits behind `sudo`, `env` or `sh -c`, and the password in `curl -u user:password`. They showed `sudo mysql -phunter2 db` in full.
- A spec saved with a byte order mark keeps its frontmatter. The whole file was read as body text, so its name and fields were lost.
- A preview withholds JSON that repeats a key, and redacts a fenced block tagged `JSON`, `json5` or `json title="x"`, or one inside a blockquote.
