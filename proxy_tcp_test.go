package main

import (
	"io"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"
)

func TestTCPProxyRelay(t *testing.T) {
	targetLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer targetLn.Close()
	targetAddr := targetLn.Addr().(*net.TCPAddr)

	var targetWg sync.WaitGroup
	targetWg.Add(1)
	go func() {
		defer targetWg.Done()
		conn, err := targetLn.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		io.Copy(conn, conn)
	}()

	logger := slog.Default()

	inst := &tcpInstance{
		name:       "test",
		listenNet:  "tcp4",
		listenAddr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0},
		targetNet:  "tcp4",
		targetAddr: targetAddr,
		timeout:    5 * time.Second,
		logger:     logger,
	}

	proxyLn, err := net.ListenTCP("tcp4", inst.listenAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer proxyLn.Close()

	proxyAddr := proxyLn.Addr().(*net.TCPAddr)

	go func() {
		conn, err := proxyLn.AcceptTCP()
		if err != nil {
			return
		}
		inst.handleConn(conn)
	}()

	client, err := net.DialTCP("tcp4", nil, proxyAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	testData := []byte("hello tcp proxy")
	client.SetDeadline(time.Now().Add(3 * time.Second))

	_, err = client.Write(testData)
	if err != nil {
		t.Fatalf("write: %v", err)
	}

	buf := make([]byte, len(testData))
	n, err := client.Read(buf)
	if err != nil {
		t.Fatalf("read: %v", err)
	}

	if string(buf[:n]) != string(testData) {
		t.Errorf("got %q, want %q", string(buf[:n]), string(testData))
	}
}
