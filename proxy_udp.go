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
	name       string
	listenNet  string
	listenAddr *net.UDPAddr
	targetNet  string
	targetAddr *net.UDPAddr
	timeout    time.Duration
	shards     []udpShard
	logger     *slog.Logger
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
					logger.Debug("reaped UDP session", "shard", i)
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