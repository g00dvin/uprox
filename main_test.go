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
		{"duplicate name", `instances: [{name: x, listen: "0.0.0.0:9000", target: "127.0.0.1:9001"}, {name: x, listen: "0.0.0.0:9001", target: "127.0.0.1:9002"}]`},
		{"bad log level", `log_level: verbose` + "\n" + `instances: [{name: x, listen: "0.0.0.0:9000", target: "127.0.0.1:9001"}]`},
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

func TestResolveAddrTCPv4(t *testing.T) {
	network, _, err := resolveTCPAddr("192.168.1.1:9000", "tcp")
	if err != nil {
		t.Fatal(err)
	}
	if network != "tcp4" {
		t.Errorf("network = %q, want tcp4", network)
	}
}

func TestResolveAddrTCPv6(t *testing.T) {
	network, _, err := resolveTCPAddr("[::1]:9000", "tcp")
	if err != nil {
		t.Fatal(err)
	}
	if network != "tcp6" {
		t.Errorf("network = %q, want tcp6", network)
	}
}

func TestParseConfigDefaultProto(t *testing.T) {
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
	if cfg.Instances[0].Proto != "udp" {
		t.Errorf("proto = %q, want udp", cfg.Instances[0].Proto)
	}
}
