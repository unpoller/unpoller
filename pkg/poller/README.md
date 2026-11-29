# poller

## UniFi Poller Core

This module ties the inputs together with the outputs.

Aggregates metrics on request. Provides CLI app and args parsing.

## Ideal

This library has no notion of "UniFi" or controllers, or Influx, or Prometheus.
This library simply provides an input interface and an output interface.
Each interface uses an `[]any` type, so any type of data can be used.
That is to say, you could write input and output plugins that work with, say,
Cisco gear, or any other network (or even non-network) data. The existing plugins
should provide ample example of how to use this library, but at some point the
godoc will improve.

## Features

- Automatically unmarshals plugin config structs from config files and/or environment variables (including `_FILE` Docker Secrets variables).
- Initializes all "imported" plugins on startup.
- Provides input plugins a Logger, requires an interface for Metrics and Events retrieval.
- Provides Output plugins an interface to retrieve Metrics and Events, and a Logger.
- Provides automatic aggregation of Metrics and Events from multiple sources.

## Environment Variable Secrets (`_FILE`)

Any `UP_*` configuration key mapped to a config struct field (including nested
structs and indexed slices) can be loaded from a file by appending `_FILE` to
its environment variable name, following the standard Docker Secrets convention:

```sh
UP_UNIFI_DEFAULT_PASS_FILE=/run/secrets/unifi_pass
UP_INFLUXDB_AUTH_TOKEN_FILE=/run/secrets/influx_token
```

Behavior and precedence:

- **Precedence**: A non-empty direct variable (`UP_FOO`) takes precedence over
  `UP_FOO_FILE` (without reading the file). If `UP_FOO` is unset or empty, a
  non-empty `UP_FOO_FILE` overrides any value loaded from a config file.
- **Collision safety**: Schema-aware matching ensures configuration fields whose
  names already end in `_file` (such as `UP_PROMETHEUS_WEB_CONFIG_FILE` or TLS
  `*_file` paths), open-ended scalar map keys, and unrelated variables (such as
  `UP_CONFIG_FILE`) are never hijacked or read as secret files.
- **Newlines & whitespace**: Trailing `\r` and `\n` characters are trimmed from
  secret files while preserving intentional spaces and internal newlines.
- **Empty `_FILE` values**: Empty or whitespace-only `_FILE` values are ignored
  cleanly.
- **File validation & limits**: Secret targets must resolve to regular files
  (symlinks such as Docker Secrets and Kubernetes `..data` mounts are followed,
  and read-only `0444`/`0440` permissions are supported; directories, FIFOs,
  sockets, and device nodes are rejected). Files are capped at 1 MiB
  (`1048576` bytes) and must not contain NUL (`\x00`) bytes (PEM
  certificates/keys and multi-line UTF-8 secrets are supported).
- **Errors**: Missing, unreadable, non-regular, oversized, or NUL-containing
  files fail startup with an error naming the environment variable and file
  path; secret contents are never logged.
- **Backwards compatibility**: Existing `file://` values in direct variables
  continue to work unchanged.
