package main

import (
	"flag"
	"log/slog"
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
			lNet, lAddr, _ := resolveAddr(inst.Listen, "udp")
			tNet, tAddr, _ := resolveAddr(inst.Target, "udp")
			u := newUDPInstance(inst.Name, lNet, lAddr, tNet, tAddr, inst.Timeout, instLogger)
			go func() { errCh <- u.run() }()

		case "tcp":
			lNet, lAddr, _ := resolveTCPAddr(inst.Listen, "tcp")
			tNet, tAddr, _ := resolveTCPAddr(inst.Target, "tcp")
			t := newTCPInstance(inst.Name, lNet, lAddr, tNet, tAddr, inst.Timeout, instLogger)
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