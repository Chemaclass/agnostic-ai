### By tool

#### Crush

- `hook run` follows the shell of Crush 0.105.0: the last command of a pipeline runs in a subshell, so `cmd | read x` no longer sets `x` for the commands after it (#4905).
