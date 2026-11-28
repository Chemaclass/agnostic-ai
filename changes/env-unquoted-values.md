### General

- An MCP or hook `env` value written without quotes, such as `PORT: 8080` or `DEBUG: true`, reaches every tool as the text you wrote. Sync dropped it without a word. `lint` still treats it as a plain setting, so it needs no `!literal`.
