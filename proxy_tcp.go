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
