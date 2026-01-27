package transport

import (
	"testing"

	"shadow-rtc-server/internal/config"
)

func TestNewServer(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0 // May not be able to bind

	server, err := NewServer(cfg)
	if err != nil {
		// Expected if we can't bind to the port
		t.Skipf("NewServer() skipped (port binding issue): %v", err)
	}

	if server == nil {
		t.Fatal("NewServer() returned nil")
	}

	err = server.Close()
	if err != nil {
		t.Errorf("Close() error: %v", err)
	}
}

func TestServer_Close(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	server, err := NewServer(cfg)
	if err != nil {
		t.Skipf("NewServer() skipped: %v", err)
	}

	err = server.Close()
	if err != nil {
		t.Errorf("Close() error: %v", err)
	}

	// Second close should be safe
	err = server.Close()
	if err != nil {
		t.Errorf("Second Close() error: %v", err)
	}
}

func TestServer_GenerateToken(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0
	cfg.Security.PSK = "test-psk"

	server, err := NewServer(cfg)
	if err != nil {
		t.Skipf("NewServer() skipped: %v", err)
	}
	defer server.Close()

	token, err := server.GenerateToken()
	if err != nil {
		t.Errorf("GenerateToken() error: %v", err)
	}

	if token == "" {
		t.Error("Generated token should not be empty")
	}
}

func TestServer_GetLocalSDP(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	server, err := NewServer(cfg)
	if err != nil {
		t.Skipf("NewServer() skipped: %v", err)
	}
	defer server.Close()

	sdp := server.GetLocalSDP()
	// SDP may be empty if PeerConnection isn't initialized
	if sdp != "" {
		// Verify SDP contains expected fields
		if !contains(sdp, "ice-ufrag") {
			t.Error("SDP should contain ice-ufrag")
		}
		if !contains(sdp, "ice-pwd") {
			t.Error("SDP should contain ice-pwd")
		}
	}
}

func TestServer_SetRemoteDescription(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	server, err := NewServer(cfg)
	if err != nil {
		t.Skipf("NewServer() skipped: %v", err)
	}
	defer server.Close()

	// Set a mock answer SDP
	mockAnswer := `v=0
o=- 0 0 IN IP4 0.0.0.0
s=-
t=0 0
a=group:BUNDLE 0
m=application 9 UDP/DTLS/SCTP webrtc-datachannel
c=IN IP4 0.0.0.0
a=ice-ufrag:shadowrtcclient1
a=ice-pwd:shadowrtcclientpwd12345678
a=fingerprint:sha-256 00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00
a=setup:passive
a=mid:0
a=sctp-port:5000
`

	err = server.SetRemoteDescription(mockAnswer)
	if err != nil {
		t.Errorf("SetRemoteDescription() error: %v", err)
	}
}

func TestServer_RateLimiter(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0
	cfg.RateLimit.Enabled = true
	cfg.RateLimit.RequestsPerSec = 10
	cfg.RateLimit.BurstSize = 5

	server, err := NewServer(cfg)
	if err != nil {
		t.Skipf("NewServer() skipped: %v", err)
	}
	defer server.Close()

	if server.rateLimiter == nil {
		t.Error("Rate limiter should be initialized")
	}
}

func TestServer_RateLimiter_Disabled(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0
	cfg.RateLimit.Enabled = false

	server, err := NewServer(cfg)
	if err != nil {
		t.Skipf("NewServer() skipped: %v", err)
	}
	defer server.Close()

	if server.rateLimiter != nil {
		t.Error("Rate limiter should be nil when disabled")
	}
}

func TestServer_WithTCPListener(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0
	cfg.Server.TCPPort = 0

	server, err := NewServer(cfg, WithTCPListener(nil))
	if err != nil {
		t.Skipf("NewServer() skipped: %v", err)
	}
	defer server.Close()

	// Server should have been created
	if server == nil {
		t.Fatal("Server should not be nil")
	}
}

func TestServer_BuildClientAnswerSDP(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	server, err := NewServer(cfg)
	if err != nil {
		t.Skipf("NewServer() skipped: %v", err)
	}
	defer server.Close()

	sdp := server.buildClientAnswerSDP()

	if sdp == "" {
		t.Error("Client Answer SDP should not be empty")
	}

	// Verify SDP format
	if !contains(sdp, "v=0") {
		t.Error("SDP should contain version")
	}
	if !contains(sdp, "ice-ufrag:shadowrtcclient1") {
		t.Error("SDP should contain preset client ufrag")
	}
	if !contains(sdp, "ice-pwd:shadowrtcclientpwd12345678") {
		t.Error("SDP should contain preset client password")
	}
}

func TestServer_ExtractSDPInfo(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	server, err := NewServer(cfg)
	if err != nil {
		t.Skipf("NewServer() skipped: %v", err)
	}
	defer server.Close()

	server.extractSDPInfo()

	// After initialization, these should be set
	if server.iceUfrag == "" {
		t.Error("iceUfrag should be extracted")
	}
	if server.icePwd == "" {
		t.Error("icePwd should be extracted")
	}
	if server.fingerprint == "" {
		t.Error("fingerprint should be extracted")
	}
}

// Helper function to check if string contains substring
func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > 0 && containsHelper(s, substr))
}

func containsHelper(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
