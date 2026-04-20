# uprox

Multi-instance UDP/TCP proxy supporting IPv4 and IPv6, configured via YAML.

## Build & Run

```
make binary
./uprox -config config.yaml
```

Or directly: `go build -o uprox . && ./uprox -config /path/to/config.yaml`

## Config

YAML format (see `config.yaml` for an example). Required per instance: `name`, `listen`, `target`. Proto defaults to `udp`, timeout defaults to `60s`, log_level defaults to `info`.

## Testing

```
go test -v ./...
```

No lint or typecheck config. `go build` and `go vet` for verification.

## Makefile

- `make binary` — build the binary
- `make install` — build, copy to /opt/uprox, install systemd service
- `make uninstall` — stop service, remove files

## Architecture

- `main.go` — entry point: parse config, set up slog, launch instances, block on signal
- `config.go` — Config/InstanceConfig structs, YAML parsing, validation, address resolution
- `proxy_udp.go` — UDP proxy: sharded client map (64 shards, FNV hash), reverseRelay, reaper
- `proxy_tcp.go` — TCP proxy: Accept→Dial→bidirectional io.Copy per connection
- UDP `addrKey` supports both IPv4 (4-byte IP) and IPv6 (16-byte IP) as a value-type map key
- Buffer pool via `sync.Pool`; all UDP packet I/O reuses pooled buffers
- Logging: `log/slog` with configurable level per config file
- Single process, one goroutine per instance

## Constraints

- `numShards` must be a power of 2.
- `-config` flag is required. No CLI flags for listen/target/timeout — everything is in YAML.
- Config validation is at startup; failures are fatal.

## Deployment

`uprox.service` deploys to `/opt/uprox/uprox` with `LimitNOFILE=65535`. Config at `/etc/uprox/config.yaml`.