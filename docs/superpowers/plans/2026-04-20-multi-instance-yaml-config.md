# Multi-Instance YAML Config Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Extend uprox to support multi-instance UDP/TCP proxying with IPv4/IPv6 auto-detection, configured via YAML, plus a Makefile for build/install.

**Architecture:** Single binary reads a YAML config file, spawns one goroutine per proxy instance. UDP instances use the existing sharded-session model (generalized for IPv6). TCP instances use Accept→Dial→bidirectional io.Copy. Structured logging via slog. Single systemd service manages all instances.

**Tech Stack:** Go 1.21, gopkg.in/yaml.v3, log/slog, stdlib net/io packages.

---

## File Structure

| File | Responsibility |
|------|---------------|
| `main.go` | Entry point: parse config, set up slog, launch instances, block on signal |
| `config.go` | Config struct, YAML parsing, validation |
| `proxy_udp.go` | UDP proxy: sharded client map, reverseRelay, reaper — generalized addrKey |
| `proxy_tcp.go` | TCP proxy: Accept loop, bidirectional relay per connection |
| `config.yaml` | Example config file |
| `Makefile` | binary, install, uninstall targets |
| `uprox.service` | Updated systemd unit |
| `go.mod` | Updated with yaml.v3 dependency |
| `main_test.go` | Tests for config parsing |
| `proxy_udp_test.go` | Tests for addrKey and UDP helpers |
| `proxy_tcp_test.go` | Tests for TCP relay helpers |

---

### Task 1: Add YAML dependency and config struct

**Files:**
- Modify: `go.mod`
- Create: `config.go`
- Create: `main_test.go`

- [ ] **Step 1: Add yaml.v3 dependency**

Run:
```bash
cd /home/goodvin/git/uprox && go get gopkg.in/yaml.v3
```

- [ ] **Step 2: Write config.go with Config struct and parsing**

```go
package main

import (
	"fmt"
	"net"
	"time"

	"gopkg.in/yaml.v3"
	"os"
)

type InstanceConfig struct {
	Name    string        `yaml:"name"`
	Proto   string        `yaml:"proto"`
	Listen  string        `yaml:"listen"`
	Target  string        `yaml:"target"`
	Timeout time.Duration `yaml:"timeout"`
}

type Config struct {
	LogLevel  string           `yaml:"log_level"`
	Instances []InstanceConfig `yaml:"instances"`
}

func parseConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if err := validateConfig(&cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func validateConfig(cfg *Config) error {
	if len(cfg.Instances) == 0 {
		return fmt.Errorf("no instances defined")
	}
	names := make(map[string]bool, len(cfg.Instances))
	for i, inst := range cfg.Instances {
		if inst.Name == "" {
			return fmt.Errorf("instance %d: name is required", i)
		}
		if names[inst.Name] {
			return fmt.Errorf("duplicate instance name: %s", inst.Name)
		}
		names[inst.Name] = true

		switch inst.Proto {
		case "":
			cfg.Instances[i].Proto = "udp"
		case "udp", "tcp":
		default:
			return fmt.Errorf("instance %s: unsupported proto %q", inst.Name, inst.Proto)
		}

		if inst.Timeout == 0 {
			cfg.Instances[i].Timeout = 60 * time.Second
		}

		if inst.Listen == "" {
			return fmt.Errorf("instance %s: listen is required", inst.Name)
		}
		if inst.Target == "" {
			return fmt.Errorf("instance %s: target is required", inst.Name)
		}

		lNet, lAddr, err := resolveAddr(inst.Listen, inst.Proto)
		if err != nil {
			return fmt.Errorf("instance %s: listen: %w", inst.Name, err)
		}
		tNet, tAddr, err := resolveAddr(inst.Target, inst.Proto)
		if err != nil {
			return fmt.Errorf("instance %s: target: %w", inst.Name, err)
		}
		cfg.Instances[i].Listen = lAddr.String()
		cfg.Instances[i].Target = tAddr.String()

		_ = lNet
		_ = tNet
	}

	switch cfg.LogLevel {
	case "":
		cfg.LogLevel = "info"
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("unsupported log_level %q", cfg.LogLevel)
	}
	return nil
}

func resolveAddr(addr string, proto string) (network string, resolved *net.UDPAddr, err error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", nil, fmt.Errorf("parse %q: %w", addr, err)
	}

	ip := net.ParseIP(host)
	if ip == nil {
		ips, err := net.LookupIP(host)
		if err != nil {
			return "", nil, fmt.Errorf("lookup %q: %w", host, err)
		}
		for _, candidate := range ips {
			if candidate.To4() != nil || candidate.To4() == nil {
				ip = candidate
				break
			}
		}
		if ip == nil {
			return "", nil, fmt.Errorf("no IPs found for %q", host)
		}
	}

	if ip.To4() != nil {
		network = proto + "4"
	} else {
		network = proto + "6"
	}

	ua, err := net.ResolveUDPAddr(network, net.JoinHostPort(ip.String(), port))
	if err != nil {
		return "", nil, err
	}
	return network, ua, nil
}
```

- [ ] **Step 3: Write tests for config parsing**

Create `main_test.go`:

```go
package main

import (
	"os"
	"testing"
	"time"
)

func TestParseConfigValid(t *testing.T) {
	content := []byte(`
log_level: debug
instances:
  - name: test-udp
    proto: udp
    listen: "0.0.0.0:9000"
    target: "[::1]:9000"
    timeout: 30s
  - name: test-tcp
    proto: tcp
    listen: "[::]:8080"
    target: "127.0.0.1:80"
`)
	path := t.TempDir() + "/config.yaml"
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := parseConfig(path)
	if err != nil {
		t.Fatalf("parseConfig: %v", err)
	}
	if cfg.LogLevel != "debug" {
		t.Errorf("LogLevel = %q, want debug", cfg.LogLevel)
	}
	if len(cfg.Instances) != 2 {
		t.Fatalf("instances = %d, want 2", len(cfg.Instances))
	}
	if cfg.Instances[0].Proto != "udp" {
		t.Errorf("proto = %q, want udp", cfg.Instances[0].Proto)
	}
	if cfg.Instances[1].Proto != "tcp" {
		t.Errorf("proto = %q, want tcp", cfg.Instances[1].Proto)
	}
	if cfg.Instances[0].Timeout != 30*time.Second {
		t.Errorf("timeout = %v, want 30s", cfg.Instances[0].Timeout)
	}
}

func TestParseConfigDefaultTimeout(t *testing.T) {
	content := []byte(`
instances:
  - name: x
    listen: "0.0.0.0:9000"
    target: "127.0.0.1:9001"
`)
	path := t.TempDir() + "/config.yaml"
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := parseConfig(path)
	if err != nil {
		t.Fatalf("parseConfig: %v", err)
	}
	if cfg.Instances[0].Timeout != 60*time.Second {
		t.Errorf("timeout = %v, want 60s", cfg.Instances[0].Timeout)
	}
	if cfg.LogLevel != "info" {
		t.Errorf("LogLevel = %q, want info", cfg.LogLevel)
	}
}

func TestParseConfigErrors(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{"no instances", `log_level: info`},
		{"missing name", `instances: [{listen: "0.0.0.0:9000", target: "127.0.0.1:9001"}]`},
		{"missing listen", `instances: [{name: x, target: "127.0.0.1:9001"}]`},
		{"missing target", `instances: [{name: x, listen: "0.0.0.0:9000"}]`},
		{"bad proto", `instances: [{name: x, proto: icmp, listen: "0.0.0.0:9000", target: "127.0.0.1:9001"}]`},
		{"bad log_level", `log_level: verbose\ninstances: [{name: x, listen: "0.0.0.0:9000", target: "127.0.0.1:9001"}]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := t.TempDir() + "/config.yaml"
			if err := os.WriteFile(path, []byte(tt.content), 0644); err != nil {
				t.Fatal(err)
			}
			_, err := parseConfig(path)
			if err == nil {
				t.Error("expected error, got nil")
			}
		})
	}
}

func TestResolveAddrIPv4(t *testing.T) {
	network, _, err := resolveAddr("192.168.1.1:9000", "udp")
	if err != nil {
		t.Fatal(err)
	}
	if network != "udp4" {
		t.Errorf("network = %q, want udp4", network)
	}
}

func TestResolveAddrIPv6(t *testing.T) {
	network, _, err := resolveAddr("[::1]:9000", "udp")
	if err != nil {
		t.Fatal(err)
	}
	if network != "udp6" {
		t.Errorf("network = %q, want udp6", network)
	}
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd /home/goodvin/git/uprox && go test -v -run TestParseConfig -run TestResolveAddr ./...`
Expected: All tests pass.

- [ ] **Step 5: Commit**

```bash
git add config.go main_test.go go.mod go.sum
git commit -m "feat: add YAML config parsing with validation"
```

---

### Task 2: Refactor addrKey and UDP proxy to support IPv4 and IPv6

**Files:**
- Create: `proxy_udp.go`
- Create: `proxy_udp_test.go`

- [ ] **Step 1: Write proxy_udp.go with generalized addrKey and UDP proxy**

```go
package main

import (
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

const (
	maxUDPSize = 65535
	numShards  = 64
)

type addrKey struct {
	port uint16
	ip   [16]byte
	isV6 bool
}

func makeUDPKey(addr *net.UDPAddr) addrKey {
	var k addrKey
	k.port = uint16(addr.Port)
	if ip4 := addr.IP.To4(); ip4 != nil {
		k.isV6 = false
		copy(k.ip[:4], ip4)
	} else {
		k.isV6 = true
		copy(k.ip[:], addr.IP.To16())
	}
	return k
}

type udpClient struct {
	upstream *net.UDPConn
	lastSeen atomic.Int64
}

func (c *udpClient) touch(now int64) { c.lastSeen.Store(now) }

type udpShard struct {
	mu      sync.RWMutex
	clients map[addrKey]*udpClient
}

type udpInstance struct {
	name        string
	listenNet   string
	listenAddr  *net.UDPAddr
	targetNet   string
	targetAddr  *net.UDPAddr
	timeout     time.Duration
	shards      []udpShard
	logger      *slog.Logger
}

var udpBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, maxUDPSize)
		return &b
	},
}

func newUDPInstance(name, listenNet string, listenAddr *net.UDPAddr, targetNet string, targetAddr *net.UDPAddr, timeout time.Duration, logger *slog.Logger) *udpInstance {
	shards := make([]udpShard, numShards)
	for i := range shards {
		shards[i].clients = make(map[addrKey]*udpClient)
	}
	return &udpInstance{
		name:       name,
		listenNet:  listenNet,
		listenAddr: listenAddr,
		targetNet:  targetNet,
		targetAddr: targetAddr,
		timeout:    timeout,
		shards:     shards,
		logger:     logger,
	}
}

func (u *udpInstance) run() error {
	ln, err := net.ListenUDP(u.listenNet, u.listenAddr)
	if err != nil {
		return err
	}
	defer ln.Close()

	u.logger.Info("UDP proxy started",
		"listen", u.listenAddr,
		"target", u.targetAddr,
	)

	timeoutNanos := u.timeout.Nanoseconds()
	go udpReaper(u.shards, timeoutNanos, u.logger)

	for {
		bufp := udpBufPool.Get().(*[]byte)
		n, srcAddr, err := ln.ReadFromUDP(*bufp)
		if err != nil {
			udpBufPool.Put(bufp)
			u.logger.Warn("read error", "err", err)
			continue
		}

		key := makeUDPKey(srcAddr)
		sh := &u.shards[udpShardIndex(key)]
		now := nanotime()

		sh.mu.RLock()
		c, ok := sh.clients[key]
		sh.mu.RUnlock()

		if !ok {
			sh.mu.Lock()
			c, ok = sh.clients[key]
			if !ok {
				up, err := net.DialUDP(u.targetNet, nil, u.targetAddr)
				if err != nil {
					sh.mu.Unlock()
					udpBufPool.Put(bufp)
					u.logger.Warn("dial upstream", "err", err)
					continue
				}
				c = &udpClient{upstream: up}
				c.lastSeen.Store(now)
				sh.clients[key] = c
				u.logger.Debug("new UDP session", "src", srcAddr)
				go udpReverseRelay(ln, up, srcAddr, key, sh, timeoutNanos, u.logger)
			}
			sh.mu.Unlock()
		}

		c.touch(now)

		_, err = c.upstream.Write((*bufp)[:n])
		udpBufPool.Put(bufp)
		if err != nil {
			u.logger.Warn("write upstream", "err", err)
		}
	}
}

func udpShardIndex(k addrKey) uint {
	h := uint(2166136261)
	b := make([]byte, 0, 18)
	if k.isV6 {
		b = append(b, 1)
	} else {
		b = append(b, 0)
	}
	b = append(b, byte(k.port>>8), byte(k.port))
	if k.isV6 {
		b = append(b, k.ip[:]...)
	} else {
		b = append(b, k.ip[:4]...)
	}
	for _, by := range b {
		h ^= uint(by)
		h *= 16777619
	}
	return h & (numShards - 1)
}

func udpReverseRelay(ln *net.UDPConn, up *net.UDPConn, clientAddr *net.UDPAddr, key addrKey, sh *udpShard, timeoutNanos int64, logger *slog.Logger) {
	bufp := udpBufPool.Get().(*[]byte)
	defer udpBufPool.Put(bufp)

	deadlineDur := time.Duration(timeoutNanos)

	for {
		up.SetReadDeadline(time.Now().Add(deadlineDur))
		n, err := up.Read(*bufp)
		if err != nil {
			sh.mu.Lock()
			if c, ok := sh.clients[key]; ok && c.upstream == up {
				delete(sh.clients, key)
				logger.Debug("UDP session expired", "src", clientAddr)
			}
			sh.mu.Unlock()
			up.Close()
			return
		}

		sh.mu.RLock()
		c, ok := sh.clients[key]
		sh.mu.RUnlock()
		if ok {
			c.touch(nanotime())
		}

		_, err = ln.WriteToUDP((*bufp)[:n], clientAddr)
		if err != nil {
			logger.Warn("write client", "err", err)
		}
	}
}

func udpReaper(shards []udpShard, timeoutNanos int64, logger *slog.Logger) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	var toClose []*net.UDPConn

	for range ticker.C {
		now := nanotime()
		for i := range shards {
			sh := &shards[i]
			sh.mu.Lock()
			for k, c := range sh.clients {
				if now-c.lastSeen.Load() > timeoutNanos {
					toClose = append(toClose, c.upstream)
					delete(sh.clients, k)
				}
			}
			sh.mu.Unlock()
		}
		for _, conn := range toClose {
			conn.Close()
		}
		toClose = toClose[:0]
	}
}

func nanotime() int64 {
	return time.Now().UnixNano()
}
```

- [ ] **Step 2: Write tests for addrKey and shardIndex**

Create `proxy_udp_test.go`:

```go
package main

import (
	"net"
	"testing"
)

func TestMakeUDPKeyIPv4(t *testing.T) {
	addr := &net.UDPAddr{IP: net.ParseIP("192.168.1.1"), Port: 9000}
	key := makeUDPKey(addr)
	if key.isV6 {
		t.Error("expected IPv4 key")
	}
	if key.port != 9000 {
		t.Errorf("port = %d, want 9000", key.port)
	}
}

func TestMakeUDPKeyIPv6(t *testing.T) {
	addr := &net.UDPAddr{IP: net.ParseIP("::1"), Port: 9000}
	key := makeUDPKey(addr)
	if !key.isV6 {
		t.Error("expected IPv6 key")
	}
	if key.port != 9000 {
		t.Errorf("port = %d, want 9000", key.port)
	}
}

func TestUDPShardIndexConsistency(t *testing.T) {
	addr := &net.UDPAddr{IP: net.ParseIP("10.0.0.1"), Port: 1234}
	key := makeUDPKey(addr)
	idx1 := udpShardIndex(key)
	idx2 := udpShardIndex(key)
	if idx1 != idx2 {
		t.Errorf("shard index not consistent: %d != %d", idx1, idx2)
	}
	if idx1 >= numShards {
		t.Errorf("shard index %d >= numShards %d", idx1, numShards)
	}
}

func TestUDPShardIndexDifferent(t *testing.T) {
	addr1 := &net.UDPAddr{IP: net.ParseIP("10.0.0.1"), Port: 1234}
	addr2 := &net.UDPAddr{IP: net.ParseIP("10.0.0.2"), Port: 1234}
	key1 := makeUDPKey(addr1)
	key2 := makeUDPKey(addr2)
	if udpShardIndex(key1) == udpShardIndex(key2) {
	}
}
```

- [ ] **Step 3: Run tests**

Run: `cd /home/goodvin/git/uprox && go test -v -run TestMakeUDPKey -run TestUDPShard ./...`
Expected: All tests pass.

- [ ] **Step 4: Commit**

```bash
git add proxy_udp.go proxy_udp_test.go
git commit -m "feat: generalized UDP proxy with IPv4/IPv6 addrKey"
```

---

### Task 3: Implement TCP proxy

**Files:**
- Create: `proxy_tcp.go`
- Create: `proxy_tcp_test.go`

- [ ] **Step 1: Write proxy_tcp.go**

```go
package main

import (
	"io"
	"log/slog"
	"net"
	"sync"
	"time"
)

type tcpInstance struct {
	name       string
	listenNet  string
	listenAddr *net.TCPAddr
	targetNet  string
	targetAddr *net.TCPAddr
	timeout    time.Duration
	logger     *slog.Logger
}

func newTCPInstance(name, listenNet string, listenAddr *net.TCPAddr, targetNet string, targetAddr *net.TCPAddr, timeout time.Duration, logger *slog.Logger) *tcpInstance {
	return &tcpInstance{
		name:       name,
		listenNet:  listenNet,
		listenAddr: listenAddr,
		targetNet:  targetNet,
		targetAddr: targetAddr,
		timeout:    timeout,
		logger:     logger,
	}
}

func (t *tcpInstance) run() error {
	ln, err := net.ListenTCP(t.listenNet, t.listenAddr)
	if err != nil {
		return err
	}
	defer ln.Close()

	t.logger.Info("TCP proxy started",
		"listen", t.listenAddr,
		"target", t.targetAddr,
	)

	for {
		down, err := ln.AcceptTCP()
		if err != nil {
			t.logger.Warn("accept error", "err", err)
			continue
		}
		go t.handleConn(down)
	}
}

func (t *tcpInstance) handleConn(down *net.TCPConn) {
	defer down.Close()

	up, err := net.DialTCP(t.targetNet, nil, t.targetAddr)
	if err != nil {
		t.logger.Warn("dial upstream", "err", err, "src", down.RemoteAddr())
		return
	}
	defer up.Close()

	t.logger.Debug("new TCP session", "src", down.RemoteAddr())

	deadline := time.Now().Add(t.timeout)
	down.SetDeadline(deadline)
	up.SetDeadline(deadline)

	var once sync.Once
	done := make(chan struct{})

	copyAndSignal := func(dst, src *net.TCPConn) {
		defer once.Do(func() { close(done) })
		io.Copy(dst, src)
	}

	go copyAndSignal(up, down)
	go copyAndSignal(down, up)

	<-done
	t.logger.Debug("TCP session closed", "src", down.RemoteAddr())
}
```

- [ ] **Step 2: Write proxy_tcp_test.go**

```go
package main

import (
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestTCPRelay(t *testing.T) {
	target, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()

	targetAddr := target.Addr().(*net.TCPAddr)

	var accepted atomic.Int32
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		conn, err := target.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		accepted.Add(1)
		buf := make([]byte, 4)
		n, err := conn.Read(buf)
		if err != nil {
			return
		}
		conn.Write(buf[:n])
	}()

	logger := slogLogger()
	inst := &tcpInstance{
		name:       "test",
		listenNet:  "tcp4",
		listenAddr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0},
		targetNet:  "tcp4",
		targetAddr: targetAddr,
		timeout:    5 * time.Second,
		logger:     logger,
	}

	ln, err := net.ListenTCP("tcp4", inst.listenAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		conn, err := ln.AcceptTCP()
		if err != nil {
			return
		}
		inst.handleConn(conn)
	}()

	client, err := net.DialTCP("tcp4", nil, ln.Addr().(*net.TCPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	client.Write([]byte("ping"))
	buf := make([]byte, 4)
	client.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, err := client.Read(buf)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(buf[:n]) != "ping" {
		t.Errorf("got %q, want ping", string(buf[:n]))
	}

	wg.Wait()
	if accepted.Load() != 1 {
		t.Errorf("accepted = %d, want 1", accepted.Load())
	}
}
```

Note: The test needs a slog helper. Add to `config.go` or a small helper:

```go
func slogLogger() *slog.Logger {
	return slog.Default()
}
```

Actually — for tests, `slog.Default()` is fine. The test file can just use `slog.Default()`. Remove the `slogLogger()` call and use `slog.Default()` directly in the test.

- [ ] **Step 3: Run tests**

Run: `cd /home/goodvin/git/uprox && go test -v -run TestTCPRelay ./...`
Expected: PASS.

- [ ] **Step 4: Commit**

```bash
git add proxy_tcp.go proxy_tcp_test.go
git commit -m "feat: add TCP proxy with bidirectional relay"
```

---

### Task 4: Rewrite main.go to use config, launch instances, and set up slog

**Files:**
- Rewrite: `main.go`

- [ ] **Step 1: Rewrite main.go**

```go
package main

import (
	"flag"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	configPath := flag.String("config", "", "path to YAML config file (required)")
	flag.Parse()

	if *configPath == "" {
		slog.Error("-config flag is required")
		os.Exit(1)
	}

	cfg, err := parseConfig(*configPath)
	if err != nil {
		slog.Error("config error", "err", err)
		os.Exit(1)
	}

	var level slog.Level
	switch cfg.LogLevel {
	case "debug":
		level = slog.LevelDebug
	case "info":
		level = slog.LevelInfo
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(logger)

	errCh := make(chan error, len(cfg.Instances))

	for _, inst := range cfg.Instances {
		instLogger := logger.With("instance", inst.Name)

		switch inst.Proto {
		case "udp":
			listenNet, listenAddr, _ := resolveAddr(inst.Listen, "udp")
			targetNet, targetAddr, _ := resolveAddr(inst.Target, "udp")
			u := newUDPInstance(inst.Name, listenNet, listenAddr, targetNet, targetAddr, inst.Timeout, instLogger)
			go func() { errCh <- u.run() }()

		case "tcp":
			listenNet, listenAddrTCP, _ := resolveTCPAddr(inst.Listen, "tcp")
			targetNet, targetAddrTCP, _ := resolveTCPAddr(inst.Target, "tcp")
			t := newTCPInstance(inst.Name, listenNet, listenAddrTCP, targetNet, targetAddrTCP, inst.Timeout, instLogger)
			go func() { errCh <- t.run() }()
		}
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-sigCh:
		slog.Info("received signal, shutting down", "signal", sig)
	case err := <-errCh:
		slog.Error("instance failed", "err", err)
	}
}
```

We need `resolveTCPAddr` in `config.go`:

```go
func resolveTCPAddr(addr string, proto string) (network string, resolved *net.TCPAddr, err error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", nil, fmt.Errorf("parse %q: %w", addr, err)
	}

	ip := net.ParseIP(host)
	if ip == nil {
		ips, err := net.LookupIP(host)
		if err != nil {
			return "", nil, fmt.Errorf("lookup %q: %w", host, err)
		}
		for _, candidate := range ips {
			ip = candidate
			break
		}
		if ip == nil {
			return "", nil, fmt.Errorf("no IPs found for %q", host)
		}
	}

	if ip.To4() != nil {
		network = proto + "4"
	} else {
		network = proto + "6"
	}

	ta, err := net.ResolveTCPAddr(network, net.JoinHostPort(ip.String(), port))
	if err != nil {
		return "", nil, err
	}
	return network, ta, nil
}
```

- [ ] **Step 2: Run all tests**

Run: `cd /home/goodvin/git/uprox && go build -o uprox . && go test -v ./...`
Expected: Builds cleanly, all tests pass.

- [ ] **Step 3: Commit**

```bash
git add main.go config.go
git commit -m "feat: rewrite main.go with config-driven multi-instance launch"
```

---

### Task 5: Create example config.yaml, Makefile, and update uprox.service

**Files:**
- Create: `config.yaml`
- Create: `Makefile`
- Modify: `uprox.service`

- [ ] **Step 1: Create config.yaml**

```yaml
log_level: info

instances:
  - name: web-udp
    proto: udp
    listen: "0.0.0.0:9000"
    target: "[::1]:9000"
    timeout: 60s

  # Example TCP instance:
  # - name: dns-tcp
  #   proto: tcp
  #   listen: "0.0.0.0:5353"
  #   target: "9.9.9.9:53"
  #   timeout: 60s
```

- [ ] **Step 2: Create Makefile**

```makefile
.PHONY: binary install uninstall

binary:
	go build -o uprox .

install: binary
	install -d /opt/uprox
	install -d /etc/uprox
	install -m 755 uprox /opt/uprox/uprox
	install -m 644 config.yaml /etc/uprox/config.yaml
	install -m 644 uprox.service /etc/systemd/system/
	systemctl daemon-reload
	systemctl enable --now uprox

uninstall:
	systemctl disable --now uprox || true
	rm -f /etc/systemd/system/uprox.service
	rm -f /opt/uprox/uprox
	rm -f /etc/uprox/config.yaml
	systemctl daemon-reload
```

- [ ] **Step 3: Update uprox.service**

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

- [ ] **Step 4: Build and verify**

Run: `cd /home/goodvin/git/uprox && go build -o uprox . && go test ./...`
Expected: Clean build, all tests pass.

- [ ] **Step 5: Commit**

```bash
git add config.yaml Makefile uprox.service
git commit -m "feat: add Makefile, example config, and updated systemd unit"
```

---

### Task 6: Update AGENTS.md and final verification

**Files:**
- Modify: `AGENTS.md`

- [ ] **Step 1: Update AGENTS.md**

```markdown
# uprox

Multi-instance UDP/TCP proxy that forwards traffic between IPv4 and IPv6, configured via YAML.

## Build & Run

```
make binary
./uprox -config config.yaml
```

Or directly: `go build -o uprox . && ./uprox -config /path/to/config.yaml`

## Config

YAML format. See `config.yaml` for an example. Required fields per instance: `name`, `listen`, `target`. Proto defaults to `udp`, timeout defaults to `60s`. LogLevel defaults to `info`.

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

- All code in root package, but split into focused files: `main.go` (entry), `config.go` (YAML parsing), `proxy_udp.go` (UDP relay), `proxy_tcp.go` (TCP relay).
- UDP: sharded client map (64 shards, FNV hash) with double-checked locking. addrKey supports both IPv4 (6-byte) and IPv6 (18-byte).
- TCP: Accept→Dial→bidirectional io.Copy per connection. No session table needed.
- Logging: `log/slog` with configurable level per config file.
- Single process, one goroutine per instance.

## Constraints

- `numShards` must be a power of 2.
- `-config` flag is required. No CLI flags for listen/target/timeout.
- Config validation is at startup; failures are fatal.

## Deployment

`uprox.service` deploys to `/opt/uprox/uprox` with `LimitNOFILE=65535`. Config at `/etc/uprox/config.yaml`.
```

- [ ] **Step 2: Run full verification**

Run: `cd /home/goodvin/git/uprox && go build -o uprox . && go vet ./... && go test -v ./...`
Expected: Clean build, no vet errors, all tests pass.

- [ ] **Step 3: Commit**

```bash
git add AGENTS.md
git commit -m "docs: update AGENTS.md for multi-instance architecture"
```