package config

import (
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// ServerConfig represents server-side configuration
type ServerConfig struct {
	Server struct {
		ListenIP   string `yaml:"listen_ip"`   // Listen IP address
		Port       int    `yaml:"port"`        // UDP listen port
		TCPPort    int    `yaml:"tcp_port"`    // TCP listen port (0 to disable)
		PublicIP   string `yaml:"public_ip"`   // Public IP address
		SinglePort bool   `yaml:"single_port"` // Enable single-port mode
		UDPPortMin int    `yaml:"udp_port_min"`
		UDPPortMax int    `yaml:"udp_port_max"`
	} `yaml:"server"`

	Security struct {
		PSK string `yaml:"psk"` // Pre-shared key
		SNI string `yaml:"sni"` // SNI masquerade domain (Note: Not effective in current version due to pion/webrtc v4 limitation)
	} `yaml:"security"`

	RateLimit struct {
		Enabled         bool `yaml:"enabled"`           // Enable rate limiting
		RequestsPerSec  int  `yaml:"requests_per_sec"`  // Requests per second limit
		BurstSize       int  `yaml:"burst_size"`        // Burst capacity
	} `yaml:"rate_limit"`

	Upstream struct {
		URL        string        `yaml:"url"`
		Timeout    time.Duration `yaml:"timeout"`
		MaxRetries int           `yaml:"max_retries"`
	} `yaml:"upstream"`

	Connection struct {
		TokenTTL          int           `yaml:"token_ttl"`
		HeartbeatInterval time.Duration `yaml:"heartbeat_interval"`
		ConnectionTimeout time.Duration `yaml:"connection_timeout"`
	} `yaml:"connection"`

	Logging struct {
		Level  string `yaml:"level"`
		Format string `yaml:"format"`
	} `yaml:"logging"`
}

// ClientConfig represents client-side configuration
type ClientConfig struct {
	Client struct {
		LocalPort       int    `yaml:"local_port"`
		ConnectionToken string `yaml:"connection_token"`
	} `yaml:"client"`

	Security struct {
		PSK string `yaml:"psk"` // Pre-shared key (must match server)
		SNI string `yaml:"sni"` // SNI masquerade domain (must match server)
	} `yaml:"security"`

	Connection struct {
		ConnectTimeout       time.Duration `yaml:"connect_timeout"`
		ReconnectInterval    time.Duration `yaml:"reconnect_interval"`
		MaxReconnectAttempts int           `yaml:"max_reconnect_attempts"`
		HeartbeatInterval    time.Duration `yaml:"heartbeat_interval"`
	} `yaml:"connection"`

	Request struct {
		Timeout       time.Duration `yaml:"timeout"`
		StreamTimeout time.Duration `yaml:"stream_timeout"`
	} `yaml:"request"`

	Logging struct {
		Level  string `yaml:"level"`
		Format string `yaml:"format"`
	} `yaml:"logging"`
}

// LoadServerConfig loads server configuration from file
func LoadServerConfig(path string) (*ServerConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config file: %w", err)
	}

	var cfg ServerConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	// Set default values
	if cfg.Server.Port == 0 {
		cfg.Server.Port = 50000
	}
	if cfg.Server.ListenIP == "" {
		cfg.Server.ListenIP = "0.0.0.0"
	}
	if cfg.Upstream.Timeout == 0 {
		cfg.Upstream.Timeout = 5 * time.Minute
	}
	if cfg.Connection.TokenTTL == 0 {
		cfg.Connection.TokenTTL = 720 // 30 days
	}
	if cfg.Connection.HeartbeatInterval == 0 {
		cfg.Connection.HeartbeatInterval = 30 * time.Second
	}
	if cfg.Connection.ConnectionTimeout == 0 {
		cfg.Connection.ConnectionTimeout = 2 * time.Minute
	}
	// Rate limiting enabled by default
	if cfg.RateLimit.RequestsPerSec == 0 {
		cfg.RateLimit.Enabled = true
		cfg.RateLimit.RequestsPerSec = 100
		cfg.RateLimit.BurstSize = 200
	}

	return &cfg, nil
}

// LoadClientConfig loads client configuration from file
func LoadClientConfig(path string) (*ClientConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config file: %w", err)
	}

	var cfg ClientConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	// Set default values
	if cfg.Client.LocalPort == 0 {
		cfg.Client.LocalPort = 8080
	}
	if cfg.Connection.ConnectTimeout == 0 {
		cfg.Connection.ConnectTimeout = 30 * time.Second
	}
	if cfg.Connection.ReconnectInterval == 0 {
		cfg.Connection.ReconnectInterval = 5 * time.Second
	}
	if cfg.Connection.MaxReconnectAttempts == 0 {
		cfg.Connection.MaxReconnectAttempts = 10
	}
	if cfg.Connection.HeartbeatInterval == 0 {
		cfg.Connection.HeartbeatInterval = 30 * time.Second
	}
	if cfg.Request.Timeout == 0 {
		cfg.Request.Timeout = 5 * time.Minute
	}
	if cfg.Request.StreamTimeout == 0 {
		cfg.Request.StreamTimeout = 60 * time.Second
	}

	return &cfg, nil
}

// DefaultServerConfig returns the default server configuration
func DefaultServerConfig() *ServerConfig {
	cfg := &ServerConfig{}
	cfg.Server.ListenIP = "0.0.0.0"
	cfg.Server.Port = 50000
	cfg.Server.SinglePort = true
	cfg.RateLimit.Enabled = true
	cfg.RateLimit.RequestsPerSec = 100
	cfg.RateLimit.BurstSize = 200
	cfg.Upstream.Timeout = 5 * time.Minute
	cfg.Upstream.MaxRetries = 3
	cfg.Connection.TokenTTL = 720
	cfg.Connection.HeartbeatInterval = 30 * time.Second
	cfg.Connection.ConnectionTimeout = 2 * time.Minute
	cfg.Logging.Level = "info"
	cfg.Logging.Format = "json"
	return cfg
}

// DefaultClientConfig returns the default client configuration
func DefaultClientConfig() *ClientConfig {
	cfg := &ClientConfig{}
	cfg.Client.LocalPort = 8080
	cfg.Connection.ConnectTimeout = 30 * time.Second
	cfg.Connection.ReconnectInterval = 5 * time.Second
	cfg.Connection.MaxReconnectAttempts = 10
	cfg.Connection.HeartbeatInterval = 30 * time.Second
	cfg.Request.Timeout = 5 * time.Minute
	cfg.Request.StreamTimeout = 60 * time.Second
	cfg.Logging.Level = "info"
	cfg.Logging.Format = "text"
	return cfg
}


# Modified at 2026-01-28T07:45:26.485875

# Modified at 2026-01-28T07:48:32.136135

# Modified at 2026-01-28T07:48:32.232816
