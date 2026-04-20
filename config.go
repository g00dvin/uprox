package main

import (
	"fmt"
	"net"
	"os"
	"time"

	"gopkg.in/yaml.v3"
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
		return nil, fmt.Errorf("validate config: %w", err)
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

		switch cfg.Instances[i].Proto {
		case "udp":
			_, lAddr, err := resolveAddr(inst.Listen, "udp")
			if err != nil {
				return fmt.Errorf("instance %s: listen: %w", inst.Name, err)
			}
			_, tAddr, err := resolveAddr(inst.Target, "udp")
			if err != nil {
				return fmt.Errorf("instance %s: target: %w", inst.Name, err)
			}
			cfg.Instances[i].Listen = lAddr.String()
			cfg.Instances[i].Target = tAddr.String()
		case "tcp":
			_, lAddr, err := resolveTCPAddr(inst.Listen, "tcp")
			if err != nil {
				return fmt.Errorf("instance %s: listen: %w", inst.Name, err)
			}
			_, tAddr, err := resolveTCPAddr(inst.Target, "tcp")
			if err != nil {
				return fmt.Errorf("instance %s: target: %w", inst.Name, err)
			}
			cfg.Instances[i].Listen = lAddr.String()
			cfg.Instances[i].Target = tAddr.String()
		}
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

	ip, err := resolveIP(host)
	if err != nil {
		return "", nil, err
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

func resolveTCPAddr(addr string, proto string) (network string, resolved *net.TCPAddr, err error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", nil, fmt.Errorf("parse %q: %w", addr, err)
	}

	ip, err := resolveIP(host)
	if err != nil {
		return "", nil, err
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

func resolveIP(host string) (net.IP, error) {
	ip := net.ParseIP(host)
	if ip != nil {
		return ip, nil
	}
	ips, err := net.LookupIP(host)
	if err != nil {
		return nil, fmt.Errorf("lookup %q: %w", host, err)
	}
	for _, candidate := range ips {
		return candidate, nil
	}
	return nil, fmt.Errorf("no IPs found for %q", host)
}
