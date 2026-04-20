# uprox

Single-file Go UDP proxy that forwards IPv4 traffic to an IPv6 upstream.

## Build & Run

```
go build -o uprox .
go run main.go -l 0.0.0.0:9000 -t [::1]:9000 -timeout 60s
```

No Makefile, no test suite, no lint/typecheck config. Standard `go build` and `go vet` are the only verification commands.

## Architecture

- `main.go` is the entire application — no sub-packages.
- Sharded client map (64 shards, FNV hash) with double-checked locking for session creation.
- Each client session spawns a `reverseRelay` goroutine; a `reaper` goroutine sweeps expired sessions every 30s.
- `addrKey` is a fixed 6-byte struct (2-byte port + 4-byte IPv4) used as a zero-alloc map key.
- Buffer pool via `sync.Pool`; all packet I/O reuses pooled buffers.

## Constraints

- IPv4 listen only (`udp4`); IPv6 upstream only (`udp6`). IPv6 listen or IPv4 upstream is not supported.
- `numShards` must be a power of 2 (masked by `& (numShards - 1)`).
- No tests exist. Add `*_test.go` next to `main.go` if writing tests.

## Deployment

`uprox.service` is a systemd unit deploying to `/opt/uprox/uprox` with `LimitNOFILE=65535`.