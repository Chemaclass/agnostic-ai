### General

- A YAML spec file with a second document after a `---` line is an error that says to move each spec to its own file. The second document was dropped without a word, so its hook, MCP server or setting never reached any tool.
- A YAML spec file whose top level is a list or a bare value is an error. It loaded as an empty spec named after the file.
