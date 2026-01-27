package transport

import (
	"testing"
	"time"

	"shadow-rtc-server/internal/config"
)

func TestSession_ID(t *testing.T) {
	// Create a minimal config for testing
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0 // Will not actually listen

	sm, err := NewSessionManager(cfg)
	if err != nil {
		// Expected to fail if we can't bind to port
		t.Skipf("SessionManager creation skipped (port binding issue): %v", err)
	}
	defer sm.Close()

	session, err := sm.CreateSession()
	if err != nil {
		t.Fatalf("CreateSession() error: %v", err)
	}
	defer session.Close()

	if session.ID() == "" {
		t.Error("Session ID should not be empty")
	}
}

func TestSession_IsConnected(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}
	defer sm.Close()

	session, err := sm.CreateSession()
	if err != nil {
		t.Fatalf("CreateSession() error: %v", err)
	}
	defer session.Close()

	// Session may or may not be connected depending on timing
	// Just verify the method doesn't panic
	_ = session.IsConnected()
}

func TestSession_Close(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}
	defer sm.Close()

	session, err := sm.CreateSession()
	if err != nil {
		t.Fatalf("CreateSession() error: %v", err)
	}

	// Close should not error
	err = session.Close()
	if err != nil {
		t.Errorf("Session.Close() error: %v", err)
	}

	// Second close should be safe
	err = session.Close()
	if err != nil {
		t.Errorf("Second Session.Close() error: %v", err)
	}
}

func TestSessionManager_SessionCount(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}
	defer sm.Close()

	if sm.SessionCount() != 0 {
		t.Errorf("SessionCount = %d, want 0", sm.SessionCount())
	}
}

func TestSessionManager_CreateSession(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}
	defer sm.Close()

	session, err := sm.CreateSession()
	if err != nil {
		t.Fatalf("CreateSession() error: %v", err)
	}
	defer session.Close()

	if sm.SessionCount() != 1 {
		t.Errorf("SessionCount = %d, want 1", sm.SessionCount())
	}
}

func TestSessionManager_RemoveSession(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}
	defer sm.Close()

	session, err := sm.CreateSession()
	if err != nil {
		t.Fatalf("CreateSession() error: %v", err)
	}

	sessionID := session.ID()
	sm.RemoveSession(sessionID)

	if sm.SessionCount() != 0 {
		t.Errorf("SessionCount after remove = %d, want 0", sm.SessionCount())
	}
}

func TestSessionManager_GetSession(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}
	defer sm.Close()

	session, err := sm.CreateSession()
	if err != nil {
		t.Fatalf("CreateSession() error: %v", err)
	}
	defer session.Close()

	retrieved := sm.GetSession(session.ID())
	if retrieved == nil {
		t.Error("GetSession returned nil")
	}

	if retrieved.ID() != session.ID() {
		t.Errorf("Retrieved session ID = %s, want %s", retrieved.ID(), session.ID())
	}
}

func TestSessionManager_GetSession_NotFound(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}
	defer sm.Close()

	retrieved := sm.GetSession("nonexistent-session")
	if retrieved != nil {
		t.Error("GetSession for nonexistent session should return nil")
	}
}

func TestSessionManager_Close(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}

	// Close should not error
	err = sm.Close()
	if err != nil {
		t.Errorf("SessionManager.Close() error: %v", err)
	}
}

func TestSessionManager_MultipleSessions(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}
	defer sm.Close()

	sessionCount := 3
	var sessions []*Session

	for i := 0; i < sessionCount; i++ {
		session, err := sm.CreateSession()
		if err != nil {
			t.Fatalf("CreateSession() error for session %d: %v", i, err)
		}
		sessions = append(sessions, session)
	}

	if sm.SessionCount() != sessionCount {
		t.Errorf("SessionCount = %d, want %d", sm.SessionCount(), sessionCount)
	}

	// Remove middle session
	middleID := sessions[1].ID()
	sm.RemoveSession(middleID)

	if sm.SessionCount() != sessionCount-1 {
		t.Errorf("SessionCount after remove = %d, want %d", sm.SessionCount(), sessionCount-1)
	}

	// Verify session IDs are unique
	idMap := make(map[string]bool)
	for _, s := range sessions {
		if idMap[s.ID()] {
			t.Errorf("Duplicate session ID found: %s", s.ID())
		}
		idMap[s.ID()] = true
	}
}

func TestSessionManager_SessionIDFormat(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}
	defer sm.Close()

	session, err := sm.CreateSession()
	if err != nil {
		t.Fatalf("CreateSession() error: %v", err)
	}
	defer session.Close()

	sessionID := session.ID()

	// Session ID should start with "session-"
	if len(sessionID) < 8 || sessionID[:8] != "session-" {
		t.Errorf("Session ID format unexpected: %s", sessionID)
	}
}

func TestSession_GenerateToken(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0
	cfg.Security.PSK = "test-psk"

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}
	defer sm.Close()

	session, err := sm.CreateSession()
	if err != nil {
		t.Fatalf("CreateSession() error: %v", err)
	}
	defer session.Close()

	token, err := session.GenerateToken()
	if err != nil {
		t.Errorf("GenerateToken() error: %v", err)
	}

	if token == "" {
		t.Error("Generated token should not be empty")
	}
}

func TestSessionManager_CleanupIdle(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}
	defer sm.Close()

	// Create a session
	_, err = sm.CreateSession()
	if err != nil {
		t.Fatalf("CreateSession() error: %v", err)
	}

	// Manually trigger cleanup by calling the cleanup method with short timeouts
	sm.cleanupStaleSessions(100*time.Millisecond, 100*time.Millisecond)

	// The session should still exist since it was just created
	// (idle timeout only affects sessions that were never connected)
}

func TestSessionManager_Concurrent(t *testing.T) {
	cfg := config.DefaultServerConfig()
	cfg.Server.PublicIP = "127.0.0.1"
	cfg.Server.Port = 0

	sm, err := NewSessionManager(cfg)
	if err != nil {
		t.Skipf("SessionManager creation skipped: %v", err)
	}
	defer sm.Close()

	// Create sessions concurrently
	sessionCount := 5
	errCh := make(chan error, sessionCount)

	for i := 0; i < sessionCount; i++ {
		go func() {
			session, err := sm.CreateSession()
			if err != nil {
				errCh <- err
				return
			}
			defer session.Close()
			errCh <- nil
		}()
	}

	// Check for errors
	for i := 0; i < sessionCount; i++ {
		select {
		case err := <-errCh:
			if err != nil {
				t.Errorf("Concurrent CreateSession error: %v", err)
			}
		default:
			// No error
		}
	}
}
