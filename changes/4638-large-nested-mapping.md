### General

- A spec with a large nested mapping, such as an MCP server `env:` of 63,000 keys, loads in linear time. `validate` took 8.7 s on it (over 20 s on a slower machine) and now takes under a second (#4638).
