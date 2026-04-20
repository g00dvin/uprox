package main

import (
	"flag"
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

const (
	maxUDPSize = 65535
	numShards  = 64
)

// addrKey is a value-type map key — no allocations on lookup.
// Supports IPv4-only (16-bit port + 4-byte IP = 6 bytes, fits in [6]byte).
type addrKey [6]byte

func makeKey(addr *net.UDPAddr) addrKey {
	var k addrKey
	ip4 := addr.IP.To4()
	k[0] = byte(addr.Port >> 8)
	k[1] = byte(addr.Port)
	copy(k[2:], ip4)
	return k
}

// client tracks a downstream client and its upstream connection.
// lastSeen is updated atomically (unix nanos) from multiple goroutines.
type client struct {
	upstream *net.UDPConn
	lastSeen atomic.Int64
}

func (c *client) touch(now int64) { c.lastSeen.Store(now) }

// shard is one bucket of the sharded client map.
type shard struct {
	mu      sync.RWMutex
	clients map[addrKey]*client
}

var bufPool = sync.Pool{
	New: func() any {
		b := make([]byte, maxUDPSize)
		return &b
	},
}

func main() {
	listenAddr := flag.String("l", "0.0.0.0:9000", "IPv4 address:port to listen on (UDP)")
	targetAddr := flag.String("t", "[::1]:9000", "IPv6 address:port to forward to (UDP)")
	timeout := flag.Duration("timeout", 60*time.Second, "Client session timeout")
	flag.Parse()

	lAddr, err := net.ResolveUDPAddr("udp4", *listenAddr)
	if err != nil {
		log.Fatalf("resolve listen: %v", err)
	}
	tAddr, err := net.ResolveUDPAddr("udp6", *targetAddr)
	if err != nil {
		log.Fatalf("resolve target: %v", err)
	}

	ln, err := net.ListenUDP("udp4", lAddr)
	if err != nil {
		log.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	log.Printf("proxying %s (udp4) -> %s (udp6)", lAddr, tAddr)

	timeoutNanos := timeout.Nanoseconds()

	// Sharded client table
	shards := make([]shard, numShards)
	for i := range shards {
		shards[i].clients = make(map[addrKey]*client)
	}

	// Reaper: sweep all shards, close expired sessions
	go reaper(shards, timeoutNanos)

	for {
		bufp := bufPool.Get().(*[]byte)
		n, srcAddr, err := ln.ReadFromUDP(*bufp)
		if err != nil {
			bufPool.Put(bufp)
			log.Printf("read: %v", err)
			continue
		}

		key := makeKey(srcAddr)
		sh := &shards[shardIndex(key)]
		now := nanotime()

		// Fast path: existing client (read lock only)
		sh.mu.RLock()
		c, ok := sh.clients[key]
		sh.mu.RUnlock()

		if !ok {
			// Slow path: create new session under write lock
			sh.mu.Lock()
			// Double-check after acquiring write lock (TOCTOU)
			c, ok = sh.clients[key]
			if !ok {
				up, err := net.DialUDP("udp6", nil, tAddr)
				if err != nil {
					sh.mu.Unlock()
					bufPool.Put(bufp)
					log.Printf("dial upstream: %v", err)
					continue
				}
				c = &client{upstream: up}
				c.lastSeen.Store(now)
				sh.clients[key] = c
				go reverseRelay(ln, up, srcAddr, key, sh, timeoutNanos)
			}
			sh.mu.Unlock()
		}

		c.touch(now)

		_, err = c.upstream.Write((*bufp)[:n])
		bufPool.Put(bufp)
		if err != nil {
			log.Printf("write upstream: %v", err)
		}
	}
}

// shardIndex picks a shard for the key. FNV-inspired fast hash.
func shardIndex(k addrKey) uint {
	h := uint(2166136261)
	for _, b := range k {
		h ^= uint(b)
		h *= 16777619
	}
	return h & (numShards - 1) // numShards must be power of 2
}

// nanotime returns monotonic-ish nanoseconds without formatting overhead.
// Uses UnixNano which is cheaper than time.Now() + .Sub().
func nanotime() int64 {
	return time.Now().UnixNano()
}

// reverseRelay copies reply packets from upstream back to the client.
// Uses a deadline only once, then resets on each received packet —
// avoids a syscall per iteration by using a longer deadline window.
func reverseRelay(ln *net.UDPConn, up *net.UDPConn, clientAddr *net.UDPAddr, key addrKey, sh *shard, timeoutNanos int64) {
	bufp := bufPool.Get().(*[]byte)
	defer bufPool.Put(bufp)

	// Convert nanos to duration once
	deadlineDur := time.Duration(timeoutNanos)

	for {
		up.SetReadDeadline(time.Now().Add(deadlineDur))
		n, err := up.Read(*bufp)
		if err != nil {
			// Timeout or closed — clean up
			sh.mu.Lock()
			if c, ok := sh.clients[key]; ok && c.upstream == up {
				delete(sh.clients, key)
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
			log.Printf("write client: %v", err)
		}
	}
}

// reaper periodically scans all shards and removes expired sessions.
func reaper(shards []shard, timeoutNanos int64) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	// Pre-allocate a reap list to avoid allocs on each tick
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
		// Close outside the locks
		for _, conn := range toClose {
			conn.Close()
		}
		toClose = toClose[:0]
	}
}

// Verify addrKey fits expectations at compile time.
var _ = [1]struct{}{}[unsafe.Sizeof(addrKey{})-6]
