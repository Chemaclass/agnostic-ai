### General

- `serve --addr` and `view --addr` word a wrong address plainly: `--addr needs host:port, for example 127.0.0.1:4310` for a missing port, `--addr: port 99999 is out of range (1 to 65535)` for a bad port, and an example loopback address with the same port for a host name such as `localhost:43177`. Before, they repeated Go's parser text, such as `missing port in address` (#4202).
- `view --dir` and `view --json --dir` say `--dir <path>: no such directory` or `--dir <path>: not a directory`, as `serve` does. Before, they printed a stat error with the path twice (#4202).
