# uprox: Multi-Instance YAML Config, IPv4/IPv6, TCP/UDP

## Overview

Extend uprox from a single-instance IPv4→IPv6 UDP proxy to a multi-instance proxy supporting any IP combination (v4↔v4, v4↔v6, v6↔v4, v6↔v6) over both UDP and TCP, configured via YAML.

## YAML Config Format

```yaml
log_level: info          # debug | info | warn | error

instances:
  - name: web-udp
    proto: udp            # udp (default) | tcp
    listen: "0.0.0.0:9000"
    target: "[::1]:9000"
    timeout: 60s          # optional, defaults to 60s

  - name: dns-tcp
    proto: tcp
    listen: "0.0.0.0:5353"
    target: "9.9.9.9:53"
    timeout: 60s
```

- `log_level`: global, controls all instances. `debug` logs per-packet/connection events; `info` logs session lifecycle; `warn` logs failures; `error` logs fatal conditions only.
- `name`: required per instance, used in log lines.
- `proto`: `udp` (default) or `tcp`.
- `listen`/`target`: address strings parsed with `net.ResolveUDPAddr` (UDP) or `net.ResolveTCPAddr` (TCP). Network family (`udp4`/`udp6`/`tcp4`/`tcp6`) is auto-detected from the IP format.
- `timeout`: per-instance override, defaults to 60s. For UDP = session reaper interval. For TCP = idle connection timeout.

## Architecture

### Single process, multiple instances

`main()` parses config, then spawns one goroutine per instance. Each instance runs its own listener. The process blocks on `select{}` or a signal handler.

### Network detection

Parse `listen` and `target` addresses. If IP is IPv4 → use `udp4`/`tcp4`. If IPv6 → use `udp6`/`tcp6`. Hostnames resolved at startup; failure is fatal.

### UDP proxy (existing, generalized)

- Same sharded client map, double-checked locking, reaper goroutine per instance.
- `addrKey` generalized: IPv4 = 6 bytes (2 port + 4 IP), IPv6 = 18 bytes (2 port + 16 IP). Use a `uint8` length prefix or switch to a struct with `ip [16]byte` + `port uint16` + `isV6 bool`.
- Each instance has its own shard array and reaper.

### TCP proxy (new)

- `Accept()` loop → for each connection, `Dial()` upstream.
- Bidirectional relay: `io.Copy` in two goroutines per connection.
- Idle timeout: `SetDeadline` on both sides; close on timeout.
- No session table needed (connections are self-tracking).

### Logging

- Use `log/slog` (stdlib, Go 1.21+).
- Structured logs with `slog.Info`, `slog.Debug`, etc.
- Instance name included as a field in every log line.

### addrKey redesign

```go
type addrKey struct {
    port uint16
    ip   [16]byte
    isV6 bool
}
```

IPv4: `isV6=false`, IP stored in bytes `[0:4]`. IPv6: `isV6=true`, all 16 bytes used. Still a value-type map key with zero allocations on lookup.

## CLI

Single flag: `-config <path>`. No `-l`, `-t`, or `-timeout` flags. The `-config` flag is required; missing config is a fatal error.

## Makefile

```makefile
binary:
	go build -o uprox .

install: binary
	cp uprox /opt/uprox/uprox
	cp config.yaml /etc/uprox/config.yaml
	cp uprox.service /etc/systemd/system/
	systemctl daemon-reload
	systemctl enable --now uprox

uninstall:
	systemctl disable --now uprox || true
	rm -f /etc/systemd/system/uprox.service
	rm -f /opt/uprox/uprox
	rm -f /etc/uprox/config.yaml
	systemctl daemon-reload
```

## systemd unit

Updated `uprox.service`:

```ini
[Unit]
Description=uprox multi-protocol proxy
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=/opt/uprox/uprox -config /etc/uprox/config.yaml
Restart=on-failure
RestartSec=3

DynamicUser=yes
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
MemoryDenyWriteExecute=yes

LimitNOFILE=65535

[Install]
WantedBy=multi-user.target
```

## Dependencies

- `gopkg.in/yaml.v3` — YAML parsing (add to `go.mod`)
- `log/slog` — structured logging (stdlib, Go 1.21+)
- All other imports remain stdlib.

## File structure

```
main.go          # entire application (refactored)
config.yaml      # example config (new)
Makefile          # build/install targets (new)
uprox.service     # updated systemd unit
go.mod            # updated with yaml.v3 dependency
```

## Migration notes

- Existing `-l`, `-t`, `-timeout` flags removed.
- Users must create a `config.yaml` equivalent to their current CLI args.
- The `addrKey` compile-time size assertion must be updated for the new struct.