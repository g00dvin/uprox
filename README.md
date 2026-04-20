# uprox

Multi-instance UDP/TCP proxy with IPv4/IPv6 support, configured via YAML.

## Features

- **Multi-instance** — Run multiple proxy instances from a single process
- **Protocol support** — UDP and TCP proxies
- **IP agnostic** — Any combination of IPv4 and IPv6 (v4↔v4, v4↔v6, v6↔v4, v6↔v6)
- **YAML configuration** — All settings in `config.yaml`, no CLI flags for instance parameters
- **Structured logging** — `log/slog` with per-instance configurable log levels
- **High performance** — UDP proxy uses 64-shard client map with FNV hashing and buffer pooling

## Quick Start

```bash
# Build
make binary

# Run with example config
./uprox -config config.yaml

# Or build directly
go build -o uprox . && ./uprox -config /path/to/config.yaml
```

## Configuration

```yaml
log_level: info  # debug, info, warn, error

instances:
  - name: web-udp
    proto: udp
    listen: "0.0.0.0:9000"
    target: "[::1]:9000"
    timeout: 60s
```

### Instance Fields

| Field | Required | Default | Description |
|-------|----------|---------|-------------|
| `name` | Yes | — | Instance identifier |
| `proto` | No | `udp` | `udp` or `tcp` |
| `listen` | Yes | — | Listen address |
| `target` | Yes | — | Target address |
| `timeout` | No | `60s` | Session/idle timeout |
| `log_level` | No | `info` | Per-instance log level |

### TCP vs UDP

- **UDP** — Sharded client map with reverse relay and session reaping
- **TCP** — Bidirectional stream relay with per-connection dial and idle timeout

## Testing

```bash
go test -v ./...
```

## Makefile Targets

| Target | Description |
|--------|-------------|
| `make binary` | Build the `uprox` binary |
| `make install` | Build, install to `/opt/uprox`, set up systemd service |
| `make uninstall` | Stop service, remove files |

## Deployment

The `make install` target:
1. Copies binary to `/opt/uprox/uprox`
2. Copies config to `/etc/uprox/config.yaml`
3. Installs `uprox.service` to systemd
4. Enables and starts the service

Requires `LimitNOFILE=65535` for high connection counts.

## Architecture

| File | Purpose |
|------|---------|
| `main.go` | Entry point: config parsing, slog setup, instance launch, signal handling |
| `config.go` | Config structs, YAML parsing, validation, address resolution |
| `proxy_udp.go` | UDP proxy with sharded client map, reverse relay, reaper |
| `proxy_tcp.go` | TCP proxy with bidirectional io.Copy and idle timeout |

UDP `addrKey` is a struct supporting both IPv4 (4-byte) and IPv6 (16-byte) addresses as map keys.
