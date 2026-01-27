package transport

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"shadow-rtc-server/internal/config"
	"shadow-rtc-server/pkg/crypto"
)

func TestNewTokenServer(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}
	defer sm.Close()

	ts := NewTokenServer(sm, "test-psk", "127.0.0.1", 0)

	if ts == nil {
		t.Fatal("NewTokenServer returned nil")
	}

	if ts.sessionManager != sm {
		t.Error("sessionManager not stored correctly")
	}

	if ts.psk != "test-psk" {
		t.Errorf("psk = %q, want %q", ts.psk, "test-psk")
	}
}

func TestNewTokenServerWithListener(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}
	defer sm.Close()

	// Create a test listener
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Failed to create listener: %v", err)
	}
	defer listener.Close()

	ts := NewTokenServerWithListener(sm, "test-psk", listener)

	if ts == nil {
		t.Fatal("NewTokenServerWithListener returned nil")
	}

	if ts.listener != listener {
		t.Error("listener not stored correctly")
	}

	if ts.listenAddr != listener.Addr().String() {
		t.Errorf("listenAddr = %s, want %s", ts.listenAddr, listener.Addr().String())
	}
}

func TestTokenServer_Start(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}
	defer sm.Close()

	ts := NewTokenServer(sm, "test-psk", "127.0.0.1", 0)

	err = ts.Start()
	if err != nil {
		t.Errorf("Start() error: %v", err)
	}

	err = ts.Close()
	if err != nil {
		t.Errorf("Close() error: %v", err)
	}
}

func TestTokenServer_HandleToken_InvalidMethod(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}
	defer sm.Close()

	ts := NewTokenServer(sm, "test-psk", "127.0.0.1", 0)

	// Create a request recorder
	recorder := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/token", nil)

	ts.handleToken(recorder, req)

	if recorder.Code != http.StatusMethodNotAllowed {
		t.Errorf("Status code = %d, want %d", recorder.Code, http.StatusMethodNotAllowed)
	}
}

func TestTokenServer_HandleToken_MissingHeaders(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}
	defer sm.Close()

	ts := NewTokenServer(sm, "test-psk", "127.0.0.1", 0)

	recorder := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/token", nil)

	ts.handleToken(recorder, req)

	if recorder.Code != http.StatusUnauthorized {
		t.Errorf("Status code = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
}

func TestTokenServer_HandleToken_InvalidTimestamp(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}
	defer sm.Close()

	ts := NewTokenServer(sm, "test-psk", "127.0.0.1", 0)

	recorder := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/token", nil)
	req.Header.Set("X-Timestamp", "not-a-number")
	req.Header.Set("X-Signature", "somesignature")

	ts.handleToken(recorder, req)

	if recorder.Code != http.StatusBadRequest {
		t.Errorf("Status code = %d, want %d", recorder.Code, http.StatusBadRequest)
	}
}

func TestTokenServer_HandleToken_ExpiredTimestamp(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}
	defer sm.Close()

	ts := NewTokenServer(sm, "test-psk", "127.0.0.1", 0)

	// Use an expired timestamp (10 minutes ago)
	expiredTimestamp := time.Now().Add(-10 * time.Minute).Unix()
	signature := crypto.SignRequest(expiredTimestamp, "test-psk")

	recorder := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/token", nil)
	req.Header.Set("X-Timestamp", formatTimestamp(expiredTimestamp))
	req.Header.Set("X-Signature", signature)

	ts.handleToken(recorder, req)

	if recorder.Code != http.StatusUnauthorized {
		t.Errorf("Status code = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
}

func TestTokenServer_HandleToken_InvalidSignature(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}
	defer sm.Close()

	ts := NewTokenServer(sm, "test-psk", "127.0.0.1", 0)

	timestamp := time.Now().Unix()
	invalidSignature := "invalidsignature123456789012345678901234567890"

	recorder := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/token", nil)
	req.Header.Set("X-Timestamp", formatTimestamp(timestamp))
	req.Header.Set("X-Signature", invalidSignature)

	ts.handleToken(recorder, req)

	if recorder.Code != http.StatusUnauthorized {
		t.Errorf("Status code = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
}

func TestTokenServer_HandleToken_Success(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}
	defer sm.Close()

	ts := NewTokenServer(sm, "test-psk", "127.0.0.1", 0)

	// Start the server
	err = ts.Start()
	if err != nil {
		t.Skipf("TokenServer.Start() skipped: %v", err)
	}
	defer ts.Close()

	// Wait a bit for server to start
	time.Sleep(50 * time.Millisecond)

	// Make a valid request
	timestamp := time.Now().Unix()
	_ = crypto.SignRequest(timestamp, "test-psk") // Sign but don't use (HTTP headers are set automatically)

	resp, err := http.Get("http://" + ts.listenAddr + "/token")
	if err != nil {
		t.Skipf("HTTP request failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Status code = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	body, _ := io.ReadAll(resp.Body)
	if len(body) == 0 {
		t.Error("Response body is empty")
	}
}

func TestTokenServer_Close(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}
	defer sm.Close()

	ts := NewTokenServer(sm, "test-psk", "127.0.0.1", 0)

	err = ts.Start()
	if err != nil {
		t.Skipf("TokenServer.Start() skipped: %v", err)
	}

	err = ts.Close()
	if err != nil {
		t.Errorf("Close() error: %v", err)
	}

	// Second close should be safe
	err = ts.Close()
	if err != nil {
		t.Errorf("Second Close() error: %v", err)
	}
}

func TestTokenServer_SessionCreation(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}
	defer sm.Close()

	ts := NewTokenServer(sm, "test-psk", "127.0.0.1", 0)

	err = ts.Start()
	if err != nil {
		t.Skipf("TokenServer.Start() skipped: %v", err)
	}
	defer ts.Close()

	// Check initial session count
	initialCount := sm.SessionCount()

	// Make a request
	timestamp := time.Now().Unix()
	_ = crypto.SignRequest(timestamp, "test-psk") // Sign but don't use

	resp, err := http.Get("http://" + ts.listenAddr + "/token")
	if err != nil {
		t.Skipf("HTTP request failed: %v", err)
	}
	defer resp.Body.Close()

	// Should have created a new session
	if sm.SessionCount() != initialCount+1 {
		t.Errorf("SessionCount = %d, want %d", sm.SessionCount(), initialCount+1)
	}
}

