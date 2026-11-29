### General

- `compare` no longer calls a `model` or `effort` map "unsupported" on a target the map leaves out. A spec with `model: {claude: opus}` now shows `excluded` with "the spec sets no model for cursor", and the row does not count as a difference.
