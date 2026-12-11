A simple multi-threaded TCP proxy in Go with support for setting
server / client keepalives and timeouts. Supports multiple configurations
and multiple blocks of configurations, e.g. different settings per
service you are proxying to.

## Usage

```sh
tcpee home.conf              # bare config path
tcpee -c home.conf           # equivalent
tcpee --config home.conf     # equivalent
```

Without arguments `/etc/tcpee.conf` is used. Any other flag or an extra
argument prints the usage and exits with status 1.

See `example.conf` for an example configuration file.

A destination that is unreachable at startup does not prevent the proxy from
starting: it is logged and retried once a minute until reachable, while the
remaining destinations are forwarded normally.
