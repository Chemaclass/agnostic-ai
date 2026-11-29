### General

- `lint` warns about a `description` that is a list, a map or a number, an agent `model` that is a list or a number, and an agent tool list with an entry that is not a name (LINT069). Before, sync copied the value into each tool as written and nothing said so.
