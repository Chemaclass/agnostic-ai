### General

- An MCP or hook `args` item written without quotes, such as `--port, 8080` or `--verbose, true`, reaches every tool as the text you wrote. Sync dropped it without a word, and `lint` reported nothing.
- A hook script is copied when its command quotes the path with single quotes or follows it with `;`, `|`, `&`, `)` or a redirect. Sync wrote the hook but not the script, so the hook failed with file not found.
- A launch command with `\$` or an escaped backtick inside double quotes runs through `sh -c`, where it kept a stray backslash.
