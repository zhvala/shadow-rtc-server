package transport

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"shadow-rtc-server/pkg/crypto"
)

func TestFetchToken_Success(t *testing.T) {
	// Create a mock token server
	psk := "test-psk"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Verify authentication headers
		timestampStr := r.Header.Get("X-Timestamp")
		signature := r.Header.Get("X-Signature")

		if timestampStr == "" || signature == "" {
			http.Error(w, "Missing authentication headers", http.StatusUnauthorized)
			return
		}

		timestamp, err := parseTimestamp(timestampStr)
		if err != nil {
			http.Error(w, "Invalid timestamp", http.StatusBadRequest)
			return
		}

		if !crypto.ValidateTimestamp(timestamp) {
			http.Error(w, "Timestamp expired", http.StatusUnauthorized)
			return
		}

		if !crypto.VerifySignature(timestamp, signature, psk) {
			http.Error(w, "Invalid signature", http.StatusUnauthorized)
			return
		}

		// Return a mock encrypted token
		mockToken := createMockToken("127.0.0.1", 50000, 0)
		encrypted, _ := crypto.Encrypt([]byte(mockToken), psk)

		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(encrypted))
	}))
	defer server.Close()

	// Fetch token
	token, err := FetchToken(server.Listener.Addr().String(), psk)
	if err != nil {
		t.Fatalf("FetchToken() error: %v", err)
	}

	if token == "" {
		t.Error("Token should not be empty")
	}
}

func TestFetchToken_MissingAuthHeaders(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Missing authentication headers", http.StatusUnauthorized)
	}))
	defer server.Close()

	_, err := FetchToken(server.Listener.Addr().String(), "test-psk")
	if err == nil {
		t.Error("FetchToken() should fail when server returns 401")
	}
}

func TestFetchToken_InvalidSignature(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Invalid signature", http.StatusUnauthorized)
	}))
	defer server.Close()

	_, err := FetchToken(server.Listener.Addr().String(), "test-psk")
	if err == nil {
		t.Error("FetchToken() should fail when signature is invalid")
	}
}

func TestFetchToken_ServerError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Internal server error", http.StatusInternalServerError)
	}))
	defer server.Close()

	_, err := FetchToken(server.Listener.Addr().String(), "test-psk")
	if err == nil {
		t.Error("FetchToken() should fail when server returns 500")
	}
}

func TestFetchToken_InvalidResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("not-valid-base64!!!"))
	}))
	defer server.Close()

	_, err := FetchToken(server.Listener.Addr().String(), "test-psk")
	if err == nil {
		t.Error("FetchToken() should fail with invalid base64")
	}
}

func TestFetchToken_InvalidDecryption(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Return valid format but wrong encryption key
		timestamp := time.Now().Unix()
		signature := crypto.SignRequest(timestamp, "wrong-psk")

		w.Header().Set("X-Timestamp", formatTimestamp(timestamp))
		w.Header().Set("X-Signature", signature)

		// Encrypt with different PSK
		mockToken := createMockToken("127.0.0.1", 50000, 0)
		encrypted, _ := crypto.Encrypt([]byte(mockToken), "different-psk")

		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(encrypted))
	}))
	defer server.Close()

	_, err := FetchToken(server.Listener.Addr().String(), "test-psk")
	if err == nil {
		t.Error("FetchToken() should fail when decryption fails")
	}
}

func TestFetchToken_Timeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Hang indefinitely
		select {}
	}))
	defer server.Close()

	_, err := FetchToken(server.Listener.Addr().String(), "test-psk")
	if err == nil {
		t.Error("FetchToken() should fail on timeout")
	}
}

func TestFetchToken_ConnectionRefused(t *testing.T) {
	// Use a port that's not listening
	_, err := FetchToken("127.0.0.1:1", "test-psk")
	if err == nil {
		t.Error("FetchToken() should fail when connection is refused")
	}
}

func TestFetchToken_AuthHeaders(t *testing.T) {
	var receivedTimestamp int64
	var receivedSignature string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedTimestampStr := r.Header.Get("X-Timestamp")
		receivedSignature = r.Header.Get("X-Signature")

		var err error
		receivedTimestamp, err = parseTimestamp(receivedTimestampStr)
		if err != nil {
			t.Logf("Failed to parse timestamp: %v", err)
		}

		// Verify timestamp is recent
		if !crypto.ValidateTimestamp(receivedTimestamp) {
			http.Error(w, "Timestamp expired", http.StatusUnauthorized)
			return
		}

		// Return mock token
		mockToken := createMockToken("127.0.0.1", 50000, 0)
		encrypted, _ := crypto.Encrypt([]byte(mockToken), "test-psk")
		w.Write([]byte(encrypted))
	}))
	defer server.Close()

	psk := "test-psk"
	_, err := FetchToken(server.Listener.Addr().String(), psk)
	if err != nil {
		t.Fatalf("FetchToken() error: %v", err)
	}

	// Verify signature was sent
	if receivedSignature == "" {
		t.Error("X-Signature header should be set")
	}

	// Verify signature is valid
	if !crypto.VerifySignature(receivedTimestamp, receivedSignature, psk) {
		t.Error("Signature verification failed")
	}
}

// Helper function to create a mock token
func createMockToken(serverIP string, udpPort, tcpPort uint16) string {
	token := map[string]interface{}{
		"v":      1,
		"ip":     serverIP,
		"port":   udpPort,
		"tcpport": tcpPort,
		"ufrag":  "testufrag",
		"pwd":    "testpwd",
		"fp":     "00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00",
		"ts":     time.Now().Unix(),
	}

	data, _ := json.Marshal(token)
	return string(data)
}

// Helper function to parse timestamp
func parseTimestamp(s string) (int64, error) {
	var ts int64
	for _, c := range s {
		if c < '0' || c > '9' {
			continue
		}
		ts = ts*10 + int64(c-'0')
	}
	return ts, nil
}

// Helper function to format timestamp
func formatTimestamp(ts int64) string {
	return time.Unix(ts, 0).Format("20060102150405")
}
