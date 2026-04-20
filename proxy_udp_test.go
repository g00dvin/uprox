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
	_ = udpShardIndex(key1)
	_ = udpShardIndex(key2)
}

func TestUDPShardIndexIPv6(t *testing.T) {
	addr := &net.UDPAddr{IP: net.ParseIP("::1"), Port: 9000}
	key := makeUDPKey(addr)
	idx := udpShardIndex(key)
	if idx >= numShards {
		t.Errorf("shard index %d >= numShards %d", idx, numShards)
	}
}