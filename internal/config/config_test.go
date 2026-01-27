package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDefaultServerConfig(t *testing.T) {
	cfg := DefaultServerConfig()

	if cfg == nil {
		t.Fatal("DefaultServerConfig() returned nil")
	}

	// Verify server defaults
	if cfg.Server.ListenIP != "0.0.0.0" {
		t.Errorf("Server.ListenIP = %q, want %q", cfg.Server.ListenIP, "0.0.0.0")
	}
	if cfg.Server.Port != 50000 {
		t.Errorf("Server.Port = %d, want %d", cfg.Server.Port, 50000)
	}
	if !cfg.Server.SinglePort {
		t.Error("Server.SinglePort should be true by default")
	}

	// Verify rate limit defaults
	if !cfg.RateLimit.Enabled {
		t.Error("RateLimit.Enabled should be true by default")
	}
	if cfg.RateLimit.RequestsPerSec != 100 {
		t.Errorf("RateLimit.RequestsPerSec = %d, want %d", cfg.RateLimit.RequestsPerSec, 100)
	}
	if cfg.RateLimit.BurstSize != 200 {
		t.Errorf("RateLimit.BurstSize = %d, want %d", cfg.RateLimit.BurstSize, 200)
	}

	// Verify upstream defaults
	if cfg.Upstream.Timeout != 5*time.Minute {
		t.Errorf("Upstream.Timeout = %v, want %v", cfg.Upstream.Timeout, 5*time.Minute)
	}
	if cfg.Upstream.MaxRetries != 3 {
		t.Errorf("Upstream.MaxRetries = %d, want %d", cfg.Upstream.MaxRetries, 3)
	}

	// Verify connection defaults
	if cfg.Connection.TokenTTL != 720 {
		t.Errorf("Connection.TokenTTL = %d, want %d", cfg.Connection.TokenTTL, 720)
	}
	if cfg.Connection.HeartbeatInterval != 30*time.Second {
		t.Errorf("Connection.HeartbeatInterval = %v, want %v", cfg.Connection.HeartbeatInterval, 30*time.Second)
	}
	if cfg.Connection.ConnectionTimeout != 2*time.Minute {
		t.Errorf("Connection.ConnectionTimeout = %v, want %v", cfg.Connection.ConnectionTimeout, 2*time.Minute)
	}

	// Verify logging defaults
	if cfg.Logging.Level != "info" {
		t.Errorf("Logging.Level = %q, want %q", cfg.Logging.Level, "info")
	}
	if cfg.Logging.Format != "json" {
		t.Errorf("Logging.Format = %q, want %q", cfg.Logging.Format, "json")
	}
}

func TestDefaultClientConfig(t *testing.T) {
	cfg := DefaultClientConfig()

	if cfg == nil {
		t.Fatal("DefaultClientConfig() returned nil")
	}

	// Verify client defaults
	if cfg.Client.LocalPort != 8080 {
		t.Errorf("Client.LocalPort = %d, want %d", cfg.Client.LocalPort, 8080)
	}

	// Verify connection defaults
	if cfg.Connection.ConnectTimeout != 30*time.Second {
		t.Errorf("Connection.ConnectTimeout = %v, want %v", cfg.Connection.ConnectTimeout, 30*time.Second)
	}
	if cfg.Connection.ReconnectInterval != 5*time.Second {
		t.Errorf("Connection.ReconnectInterval = %v, want %v", cfg.Connection.ReconnectInterval, 5*time.Second)
	}
	if cfg.Connection.MaxReconnectAttempts != 10 {
		t.Errorf("Connection.MaxReconnectAttempts = %d, want %d", cfg.Connection.MaxReconnectAttempts, 10)
	}
	if cfg.Connection.HeartbeatInterval != 30*time.Second {
		t.Errorf("Connection.HeartbeatInterval = %v, want %v", cfg.Connection.HeartbeatInterval, 30*time.Second)
	}

	// Verify request defaults
	if cfg.Request.Timeout != 5*time.Minute {
		t.Errorf("Request.Timeout = %v, want %v", cfg.Request.Timeout, 5*time.Minute)
	}
	if cfg.Request.StreamTimeout != 60*time.Second {
		t.Errorf("Request.StreamTimeout = %v, want %v", cfg.Request.StreamTimeout, 60*time.Second)
	}

	// Verify logging defaults
	if cfg.Logging.Level != "info" {
		t.Errorf("Logging.Level = %q, want %q", cfg.Logging.Level, "info")
	}
	if cfg.Logging.Format != "text" {
		t.Errorf("Logging.Format = %q, want %q", cfg.Logging.Format, "text")
	}
}

func TestLoadServerConfig(t *testing.T) {
	// Create a temporary config file
	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "server.yaml")

	configContent := `
server:
  listen_ip: "192.168.1.1"
  port: 8080
  public_ip: "203.0.113.1"
  single_port: false
  udp_port_min: 10000
  udp_port_max: 20000

security:
  psk: "test-secret"
  sni: "example.com"

rate_limit:
  enabled: true
  requests_per_sec: 50
  burst_size: 100

upstream:
  url: "https://api.example.com"
  timeout: 10m
  max_retries: 5

connection:
  token_ttl: 360
  heartbeat_interval: 60s
  connection_timeout: 5m

logging:
  level: "debug"
  format: "text"
`

	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatalf("Failed to write config file: %v", err)
	}

	cfg, err := LoadServerConfig(configPath)
	if err != nil {
		t.Fatalf("LoadServerConfig() error: %v", err)
	}

	// Verify loaded values
	if cfg.Server.ListenIP != "192.168.1.1" {
		t.Errorf("Server.ListenIP = %q, want %q", cfg.Server.ListenIP, "192.168.1.1")
	}
	if cfg.Server.Port != 8080 {
		t.Errorf("Server.Port = %d, want %d", cfg.Server.Port, 8080)
	}
	if cfg.Server.PublicIP != "203.0.113.1" {
		t.Errorf("Server.PublicIP = %q, want %q", cfg.Server.PublicIP, "203.0.113.1")
	}
	if cfg.Server.SinglePort != false {
		t.Error("Server.SinglePort should be false")
	}
	if cfg.Security.PSK != "test-secret" {
		t.Errorf("Security.PSK = %q, want %q", cfg.Security.PSK, "test-secret")
	}
	if cfg.RateLimit.RequestsPerSec != 50 {
		t.Errorf("RateLimit.RequestsPerSec = %d, want %d", cfg.RateLimit.RequestsPerSec, 50)
	}
	if cfg.Upstream.URL != "https://api.example.com" {
		t.Errorf("Upstream.URL = %q, want %q", cfg.Upstream.URL, "https://api.example.com")
	}
	if cfg.Connection.TokenTTL != 360 {
		t.Errorf("Connection.TokenTTL = %d, want %d", cfg.Connection.TokenTTL, 360)
	}
	if cfg.Logging.Level != "debug" {
		t.Errorf("Logging.Level = %q, want %q", cfg.Logging.Level, "debug")
	}
}

func TestLoadServerConfig_Defaults(t *testing.T) {
	// Create a minimal config file to test default value fallbacks
	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "server.yaml")

	configContent := `
server:
  public_ip: "1.2.3.4"
upstream:
  url: "http://localhost"
`

	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatalf("Failed to write config file: %v", err)
	}

	cfg, err := LoadServerConfig(configPath)
	if err != nil {
		t.Fatalf("LoadServerConfig() error: %v", err)
	}

	// Verify defaults are applied
	if cfg.Server.Port != 50000 {
		t.Errorf("Server.Port should default to 50000, got %d", cfg.Server.Port)
	}
	if cfg.Server.ListenIP != "0.0.0.0" {
		t.Errorf("Server.ListenIP should default to 0.0.0.0, got %q", cfg.Server.ListenIP)
	}
	if cfg.Connection.TokenTTL != 720 {
		t.Errorf("Connection.TokenTTL should default to 720, got %d", cfg.Connection.TokenTTL)
	}
}

func TestLoadServerConfig_FileNotFound(t *testing.T) {
	_, err := LoadServerConfig("/nonexistent/path/config.yaml")
	if err == nil {
		t.Error("LoadServerConfig() should fail for nonexistent file")
	}
}

func TestLoadServerConfig_InvalidYAML(t *testing.T) {
	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "invalid.yaml")

	invalidContent := `
server:
  port: "not-a-number"
  [invalid yaml
`

	if err := os.WriteFile(configPath, []byte(invalidContent), 0644); err != nil {
		t.Fatalf("Failed to write config file: %v", err)
	}

	_, err := LoadServerConfig(configPath)
	if err == nil {
		t.Error("LoadServerConfig() should fail for invalid YAML")
	}
}

func TestLoadClientConfig(t *testing.T) {
	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "client.yaml")

	configContent := `
client:
  local_port: 3000
  connection_token: "test-token"

security:
  psk: "client-secret"
  sni: "client.example.com"

connection:
  connect_timeout: 60s
  reconnect_interval: 10s
  max_reconnect_attempts: 20
  heartbeat_interval: 45s

request:
  timeout: 10m
  stream_timeout: 2m

logging:
  level: "warn"
  format: "json"
`

	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatalf("Failed to write config file: %v", err)
	}

	cfg, err := LoadClientConfig(configPath)
	if err != nil {
		t.Fatalf("LoadClientConfig() error: %v", err)
	}

	// Verify loaded values
	if cfg.Client.LocalPort != 3000 {
		t.Errorf("Client.LocalPort = %d, want %d", cfg.Client.LocalPort, 3000)
	}
	if cfg.Client.ConnectionToken != "test-token" {
		t.Errorf("Client.ConnectionToken = %q, want %q", cfg.Client.ConnectionToken, "test-token")
	}
	if cfg.Security.PSK != "client-secret" {
		t.Errorf("Security.PSK = %q, want %q", cfg.Security.PSK, "client-secret")
	}
	if cfg.Connection.ConnectTimeout != 60*time.Second {
		t.Errorf("Connection.ConnectTimeout = %v, want %v", cfg.Connection.ConnectTimeout, 60*time.Second)
	}
	if cfg.Connection.MaxReconnectAttempts != 20 {
		t.Errorf("Connection.MaxReconnectAttempts = %d, want %d", cfg.Connection.MaxReconnectAttempts, 20)
	}
	if cfg.Request.Timeout != 10*time.Minute {
		t.Errorf("Request.Timeout = %v, want %v", cfg.Request.Timeout, 10*time.Minute)
	}
	if cfg.Logging.Level != "warn" {
		t.Errorf("Logging.Level = %q, want %q", cfg.Logging.Level, "warn")
	}
}

func TestLoadClientConfig_Defaults(t *testing.T) {
	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "client.yaml")

	configContent := `
client:
  connection_token: "minimal-token"
`

	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatalf("Failed to write config file: %v", err)
	}

	cfg, err := LoadClientConfig(configPath)
	if err != nil {
		t.Fatalf("LoadClientConfig() error: %v", err)
	}

	// Verify defaults are applied
	if cfg.Client.LocalPort != 8080 {
		t.Errorf("Client.LocalPort should default to 8080, got %d", cfg.Client.LocalPort)
	}
	if cfg.Connection.ConnectTimeout != 30*time.Second {
		t.Errorf("Connection.ConnectTimeout should default to 30s, got %v", cfg.Connection.ConnectTimeout)
	}
	if cfg.Connection.MaxReconnectAttempts != 10 {
		t.Errorf("Connection.MaxReconnectAttempts should default to 10, got %d", cfg.Connection.MaxReconnectAttempts)
	}
}

func TestLoadClientConfig_FileNotFound(t *testing.T) {
	_, err := LoadClientConfig("/nonexistent/path/config.yaml")
	if err == nil {
		t.Error("LoadClientConfig() should fail for nonexistent file")
	}
}

func TestLoadClientConfig_InvalidYAML(t *testing.T) {
	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "invalid.yaml")

	invalidContent := `
client:
  local_port: [invalid
`

	if err := os.WriteFile(configPath, []byte(invalidContent), 0644); err != nil {
		t.Fatalf("Failed to write config file: %v", err)
	}

	_, err := LoadClientConfig(configPath)
	if err == nil {
		t.Error("LoadClientConfig() should fail for invalid YAML")
	}
}

func TestServerConfig_EmptyFile(t *testing.T) {
	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "empty.yaml")

	if err := os.WriteFile(configPath, []byte(""), 0644); err != nil {
		t.Fatalf("Failed to write config file: %v", err)
	}

	cfg, err := LoadServerConfig(configPath)
	if err != nil {
		t.Fatalf("LoadServerConfig() error: %v", err)
	}

	// Should have all defaults
	if cfg.Server.Port != 50000 {
		t.Errorf("Server.Port should default to 50000, got %d", cfg.Server.Port)
	}
}

func TestClientConfig_EmptyFile(t *testing.T) {
	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "empty.yaml")

	if err := os.WriteFile(configPath, []byte(""), 0644); err != nil {
		t.Fatalf("Failed to write config file: %v", err)
	}

	cfg, err := LoadClientConfig(configPath)
	if err != nil {
		t.Fatalf("LoadClientConfig() error: %v", err)
	}

	// Should have all defaults
	if cfg.Client.LocalPort != 8080 {
		t.Errorf("Client.LocalPort should default to 8080, got %d", cfg.Client.LocalPort)
	}
}
