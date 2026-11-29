### General

- A project config loads the same values with and without `agnostic-ai.local.yaml`. With the local file present, an unquoted value such as `1.10` or `010` in a text setting was read as the number `1.1` or `8`.
