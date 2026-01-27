package transport

import (
	"testing"
	"time"

	"shadow-rtc-server/internal/config"
	"shadow-rtc-server/pkg/sdp"
)

func TestClient_IsConnected(t *testing.T) {
	// Create a minimal valid token
	token := createTestToken(t, "127.0.0.1", 50000, 0, "")

	cfg := config.DefaultClientConfig()
	cfg.Client.ConnectionToken = token
	cfg.Client.LocalPort = 8080

	client, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient() error: %v", err)
	}
	defer client.Close()

	// Initially should not be connected
	if client.IsConnected() {
		t.Error("Client should not be connected initially")
	}
}

func TestClient_DisconnectCh(t *testing.T) {
	token := createTestToken(t, "127.0.0.1", 50000, 0, "")

	cfg := config.DefaultClientConfig()
	cfg.Client.ConnectionToken = token
	cfg.Client.LocalPort = 8080

	client, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient() error: %v", err)
	}
	defer client.Close()

	ch := client.DisconnectCh()
	if ch == nil {
		t.Error("DisconnectCh() should return a channel")
	}
}

func TestClient_RefreshToken_NoServerAddr(t *testing.T) {
	token := createTestToken(t, "127.0.0.1", 50000, 0, "")

	cfg := config.DefaultClientConfig()
	cfg.Client.ConnectionToken = token
	cfg.Client.LocalPort = 8080

	client, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient() error: %v", err)
	}
	defer client.Close()

	err = client.RefreshToken()
	if err == nil {
		t.Error("RefreshToken() should fail without server address")
	}
}

func TestClient_RefreshToken_NoPSK(t *testing.T) {
	token := createTestToken(t, "127.0.0.1", 50000, 0, "")

	cfg := config.DefaultClientConfig()
	cfg.Client.ConnectionToken = token
	cfg.Client.LocalPort = 8080

	client, err := NewClientWithServerAddr(cfg, "127.0.0.1:8080")
	if err != nil {
		t.Fatalf("NewClient() error: %v", err)
	}
	defer client.Close()

	err = client.RefreshToken()
	if err == nil {
		t.Error("RefreshToken() should fail without PSK")
	}
}

func TestClient_Close(t *testing.T) {
	token := createTestToken(t, "127.0.0.1", 50000, 0, "")

	cfg := config.DefaultClientConfig()
	cfg.Client.ConnectionToken = token
	cfg.Client.LocalPort = 8080

	client, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient() error: %v", err)
	}

	err = client.Close()
	if err != nil {
		t.Errorf("Close() error: %v", err)
	}

	// Second close should be safe
	err = client.Close()
	if err != nil {
		t.Errorf("Second Close() error: %v", err)
	}
}

func TestClient_NewClientWithServerAddr(t *testing.T) {
	token := createTestToken(t, "127.0.0.1", 50000, 0, "")

	cfg := config.DefaultClientConfig()
	cfg.Client.ConnectionToken = token
	cfg.Client.LocalPort = 8080

	client, err := NewClientWithServerAddr(cfg, "192.168.1.100:8080")
	if err != nil {
		t.Fatalf("NewClientWithServerAddr() error: %v", err)
	}
	defer client.Close()

	if client == nil {
		t.Fatal("Client should not be nil")
	}
}

func TestClient_NewClient_InvalidToken(t *testing.T) {
	cfg := config.DefaultClientConfig()
	cfg.Client.ConnectionToken = "invalid-token-base64!!!"
	cfg.Client.LocalPort = 8080

	_, err := NewClient(cfg)
	if err == nil {
		t.Error("NewClient() should fail with invalid token")
	}
}

func TestClient_NewClient_ExpiredToken(t *testing.T) {
	// Create an expired token
	expiredToken := createExpiredTestToken(t)

	cfg := config.DefaultClientConfig()
	cfg.Client.ConnectionToken = expiredToken
	cfg.Client.LocalPort = 8080

	_, err := NewClient(cfg)
	if err == nil {
		t.Error("NewClient() should fail with expired token")
	}
}

func TestClient_NewClient_PSKRequired(t *testing.T) {
	// Create a token with PSK
	token := createTestToken(t, "127.0.0.1", 50000, 0, "test-psk")

	cfg := config.DefaultClientConfig()
	cfg.Client.ConnectionToken = token
	cfg.Client.LocalPort = 8080
	// Don't set PSK in config

	_, err := NewClient(cfg)
	if err == nil {
		t.Error("NewClient() should fail when PSK is required but not provided")
	}
}

func TestClient_NewClient_PSKMismatch(t *testing.T) {
	// Create a token with PSK
	token := createTestToken(t, "127.0.0.1", 50000, 0, "test-psk")

	cfg := config.DefaultClientConfig()
	cfg.Client.ConnectionToken = token
	cfg.Client.LocalPort = 8080
	cfg.Security.PSK = "wrong-psk"

	_, err := NewClient(cfg)
	if err == nil {
		t.Error("NewClient() should fail when PSK doesn't match")
	}
}

func TestClient_NewClient_SNIFallback(t *testing.T) {
	token := createTestToken(t, "127.0.0.1", 50000, 0, "")
	tokenObj, _ := sdp.DecodeToken(token)
	tokenObj.SNI = "example.com"
	tokenStr, _ := tokenObj.Encode()

	cfg := config.DefaultClientConfig()
	cfg.Client.ConnectionToken = tokenStr
	cfg.Client.LocalPort = 8080

	client, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient() error: %v", err)
	}
	defer client.Close()

	// SNI should be set from token
	if cfg.Security.SNI != "example.com" {
		t.Errorf("SNI should be set from token, got %q", cfg.Security.SNI)
	}
}

// Helper function to create a test token
func createTestToken(t *testing.T, serverIP string, udpPort, tcpPort uint16, psk string) string {
	token := &sdp.ConnectionToken{
		Version:     1,
		ServerIP:    serverIP,
		UDPPort:     udpPort,
		TCPPort:     tcpPort,
		ICEUfrag:    "testufrag",
		ICEPwd:      "testpwd123456789012345678",
		Fingerprint: "00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00",
		Timestamp:   time.Now().Unix(),
	}

	if psk != "" {
		token.PSKHash = sdp.HashPSK(psk)
	}

	return token.Encode()
}

// Helper function to create an expired test token
func createExpiredTestToken(t *testing.T) string {
	token := &sdp.ConnectionToken{
		Version:     1,
		ServerIP:    "127.0.0.1",
		UDPPort:     50000,
		TCPPort:     0,
		ICEUfrag:    "testufrag",
		ICEPwd:      "testpwd123456789012345678",
		Fingerprint: "00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00",
		Timestamp:   time.Now().Add(-30 * 24 * time.Hour).Unix(), // 30 days ago
	}

	return token.Encode()
}
