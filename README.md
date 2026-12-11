A simple multi-threaded TCP proxy in Go with support for setting
server / client keepalives and timeouts. Supports multiple configurations
and multiple blocks of configurations, e.g. different settings per
service you are proxying to.

## Usage

```sh
tcpee home.conf              # bare config path
tcpee -c home.conf           # equivalent
tcpee --config home.conf     # equivalent

tcpee -e work                # write work.conf from example.conf, then exit
tcpee -t 4456,192.168.2.5:5432  # no config file: 0.0.0.0:4456 -> 192.168.2.5:5432
```

Without arguments `/etc/tcpee.conf` is used. Any other flag or an extra
argument prints the usage and exits with status 1.

See `example.conf` for an example configuration file.

### Generating a config

`-e $name` creates `$name.conf` in the current directory with the content of
`./example.conf`. If `./example.conf` does not exist, the bundled copy is
written first so it can be edited and reused. The command exits after writing;
an existing target file is never overwritten.

### Temporary proxies

`-t` starts proxies without any configuration file and may be repeated:

```sh
tcpee -t 4456,192.168.2.5:5432 -t 6379,192.168.2.6:6379 \
      -server-timeout 300s -client-timeout 300s \
      -server-keepalive 150s -client-keepalive 150s
```

The listen side is a bare port (bound to `0.0.0.0`) or an explicit `host:port`.
Temporary mode options are optional and default to the values in
`example.conf`: `-server-timeout 300s`, `-client-timeout 300s`,
`-server-keepalive 150s`, `-client-keepalive 150s`, `-proxy-proto false`.
They are only valid together with `-t`.

A destination that is unreachable at startup does not prevent the proxy from
starting: it is logged and retried once a minute until reachable, while the
remaining destinations are forwarded normally.
