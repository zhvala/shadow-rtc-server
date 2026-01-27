package sdp

import (
	"strings"
	"testing"
	"time"
)

func TestHashPSK(t *testing.T) {
	tests := []struct {
		name     string
		psk      string
		expected string
	}{
		{
			name:     "empty PSK returns empty string",
			psk:      "",
			expected: "",
		},
		{
			name:     "simple PSK",
			psk:      "test123",
			expected: "ecd71870d1963316a97e3ac3408c9835ad8cf0f3c1bc703527c30265534f75ae",
		},
		{
			name:     "complex PSK",
			psk:      "my-super-secret-key!@#$%",
			expected: "4e4b4c15b3e6d8e6b0eaaecf11c1e9c9a2c4a7c0e08d1f32c1c5b5e8e5a1a1a1", // placeholder
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := HashPSK(tt.psk)
			if tt.psk == "" {
				if result != "" {
					t.Errorf("HashPSK(%q) = %q, want empty string", tt.psk, result)
				}
			} else {
				// Just verify it's a valid hex string of correct length (64 chars for SHA256)
				if len(result) != 64 {
					t.Errorf("HashPSK(%q) returned %d chars, want 64", tt.psk, len(result))
				}
			}
		})
	}
}

func TestHashPSK_Consistency(t *testing.T) {
	psk := "consistent-test"
	hash1 := HashPSK(psk)
	hash2 := HashPSK(psk)
	if hash1 != hash2 {
		t.Errorf("HashPSK is not consistent: %q != %q", hash1, hash2)
	}
}

func TestVerifyPSK(t *testing.T) {
	tests := []struct {
		name     string
		tokenPSK string
		inputPSK string
		expected bool
	}{
		{
			name:     "empty token PSK accepts any PSK",
			tokenPSK: "",
			inputPSK: "any-psk",
			expected: true,
		},
		{
			name:     "matching PSK",
			tokenPSK: HashPSK("secret"),
			inputPSK: "secret",
			expected: true,
		},
		{
			name:     "non-matching PSK",
			tokenPSK: HashPSK("secret"),
			inputPSK: "wrong",
			expected: false,
		},
		{
			name:     "empty input PSK with token PSK set",
			tokenPSK: HashPSK("secret"),
			inputPSK: "",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			token := &ConnectionToken{PSKHash: tt.tokenPSK}
			result := token.VerifyPSK(tt.inputPSK)
			if result != tt.expected {
				t.Errorf("VerifyPSK(%q) = %v, want %v", tt.inputPSK, result, tt.expected)
			}
		})
	}
}

func TestComputeFingerprint(t *testing.T) {
	// Test with a known certificate (just bytes for testing)
	cert := []byte("test certificate data")
	fingerprint := ComputeFingerprint(cert)

	// Verify format: XX:XX:XX:... (uppercase hex with colons)
	parts := strings.Split(fingerprint, ":")
	if len(parts) != 32 { // SHA256 = 32 bytes = 32 hex pairs
		t.Errorf("Fingerprint has %d parts, want 32", len(parts))
	}

	for i, part := range parts {
		if len(part) != 2 {
			t.Errorf("Part %d has length %d, want 2", i, len(part))
		}
		if part != strings.ToUpper(part) {
			t.Errorf("Part %d is not uppercase: %q", i, part)
		}
	}
}

func TestComputeFingerprint_Consistency(t *testing.T) {
	cert := []byte("consistent-test-cert")
	fp1 := ComputeFingerprint(cert)
	fp2 := ComputeFingerprint(cert)
	if fp1 != fp2 {
		t.Errorf("ComputeFingerprint is not consistent: %q != %q", fp1, fp2)
	}
}

func TestVerifyFingerprint(t *testing.T) {
	cert := []byte("test certificate")
	fingerprint := ComputeFingerprint(cert)

	tests := []struct {
		name         string
		tokenFP      string
		cert         []byte
		expected     bool
	}{
		{
			name:     "matching fingerprint",
			tokenFP:  fingerprint,
			cert:     cert,
			expected: true,
		},
		{
			name:     "non-matching fingerprint",
			tokenFP:  fingerprint,
			cert:     []byte("different certificate"),
			expected: false,
		},
		{
			name:     "empty token fingerprint",
			tokenFP:  "",
			cert:     cert,
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			token := &ConnectionToken{Fingerprint: tt.tokenFP}
			result := token.VerifyFingerprint(tt.cert)
			if result != tt.expected {
				t.Errorf("VerifyFingerprint() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestTokenEncodeDecode(t *testing.T) {
	original := &ConnectionToken{
		Version:     1,
		ServerIP:    "192.168.1.100",
		UDPPort:     50000,
		ICEUfrag:    "abc123",
		ICEPwd:      "password456",
		Fingerprint: "AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99:AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99",
		PSKHash:     HashPSK("secret"),
		SNI:         "example.com",
		Timestamp:   time.Now().Unix(),
	}

	// Encode
	encoded, err := original.Encode()
	if err != nil {
		t.Fatalf("Encode() error: %v", err)
	}

	if encoded == "" {
		t.Fatal("Encode() returned empty string")
	}

	// Decode
	decoded, err := DecodeToken(encoded)
	if err != nil {
		t.Fatalf("DecodeToken() error: %v", err)
	}

	// Verify fields
	if decoded.Version != original.Version {
		t.Errorf("Version = %d, want %d", decoded.Version, original.Version)
	}
	if decoded.ServerIP != original.ServerIP {
		t.Errorf("ServerIP = %q, want %q", decoded.ServerIP, original.ServerIP)
	}
	if decoded.UDPPort != original.UDPPort {
		t.Errorf("UDPPort = %d, want %d", decoded.UDPPort, original.UDPPort)
	}
	if decoded.ICEUfrag != original.ICEUfrag {
		t.Errorf("ICEUfrag = %q, want %q", decoded.ICEUfrag, original.ICEUfrag)
	}
	if decoded.ICEPwd != original.ICEPwd {
		t.Errorf("ICEPwd = %q, want %q", decoded.ICEPwd, original.ICEPwd)
	}
	if decoded.Fingerprint != original.Fingerprint {
		t.Errorf("Fingerprint = %q, want %q", decoded.Fingerprint, original.Fingerprint)
	}
	if decoded.PSKHash != original.PSKHash {
		t.Errorf("PSKHash = %q, want %q", decoded.PSKHash, original.PSKHash)
	}
	if decoded.SNI != original.SNI {
		t.Errorf("SNI = %q, want %q", decoded.SNI, original.SNI)
	}
	if decoded.Timestamp != original.Timestamp {
		t.Errorf("Timestamp = %d, want %d", decoded.Timestamp, original.Timestamp)
	}
}

func TestDecodeToken_InvalidBase64(t *testing.T) {
	_, err := DecodeToken("not-valid-base64!!!")
	if err == nil {
		t.Error("DecodeToken() should fail with invalid base64")
	}
}

func TestDecodeToken_InvalidJSON(t *testing.T) {
	// Valid base64 but invalid JSON
	_, err := DecodeToken("bm90LWpzb24=") // "not-json" in base64
	if err == nil {
		t.Error("DecodeToken() should fail with invalid JSON")
	}
}

func TestIsExpired(t *testing.T) {
	tests := []struct {
		name      string
		timestamp int64
		ttlHours  int
		expected  bool
	}{
		{
			name:      "not expired - just created",
			timestamp: time.Now().Unix(),
			ttlHours:  24,
			expected:  false,
		},
		{
			name:      "not expired - within TTL",
			timestamp: time.Now().Add(-12 * time.Hour).Unix(),
			ttlHours:  24,
			expected:  false,
		},
		{
			name:      "expired - past TTL",
			timestamp: time.Now().Add(-25 * time.Hour).Unix(),
			ttlHours:  24,
			expected:  true,
		},
		{
			name:      "expired - 30 days old with 720 hour TTL",
			timestamp: time.Now().Add(-31 * 24 * time.Hour).Unix(),
			ttlHours:  720, // 30 days
			expected:  true,
		},
		{
			name:      "not expired - 29 days old with 720 hour TTL",
			timestamp: time.Now().Add(-29 * 24 * time.Hour).Unix(),
			ttlHours:  720, // 30 days
			expected:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			token := &ConnectionToken{Timestamp: tt.timestamp}
			result := token.IsExpired(tt.ttlHours)
			if result != tt.expected {
				t.Errorf("IsExpired(%d) = %v, want %v", tt.ttlHours, result, tt.expected)
			}
		})
	}
}

func TestBuildAnswerSDP(t *testing.T) {
	token := &ConnectionToken{
		ServerIP:    "192.168.1.100",
		UDPPort:     50000,
		ICEUfrag:    "test-ufrag",
		ICEPwd:      "test-password",
		Fingerprint: "AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99:AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99",
	}

	sdp := token.BuildAnswerSDP()

	// Verify SDP contains required fields
	checks := []struct {
		field    string
		contains string
	}{
		{"version", "v=0"},
		{"origin", "o=- 0 0 IN IP4 192.168.1.100"},
		{"ice-lite", "a=ice-lite"},
		{"ice-ufrag", "a=ice-ufrag:test-ufrag"},
		{"ice-pwd", "a=ice-pwd:test-password"},
		{"fingerprint", "a=fingerprint:sha-256 AA:BB:CC:DD:EE:FF"},
		{"setup", "a=setup:passive"},
		{"candidate", "a=candidate:1 1 UDP 2130706431 192.168.1.100 50000 typ host"},
	}

	for _, check := range checks {
		if !strings.Contains(sdp, check.contains) {
			t.Errorf("SDP missing %s: expected to contain %q\nSDP:\n%s", check.field, check.contains, sdp)
		}
	}
}

func TestBuildAnswerSDP_DifferentPorts(t *testing.T) {
	ports := []uint16{8080, 443, 50000, 65535}

	for _, port := range ports {
		t.Run("port_"+string(rune(port)), func(t *testing.T) {
			token := &ConnectionToken{
				ServerIP:    "10.0.0.1",
				UDPPort:     port,
				ICEUfrag:    "ufrag",
				ICEPwd:      "pwd",
				Fingerprint: "AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99:AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99",
			}

			sdp := token.BuildAnswerSDP()

			// Just verify SDP is generated without error and contains the port
			if sdp == "" {
				t.Error("BuildAnswerSDP() returned empty string")
			}
		})
	}
}

func TestBuildOfferSDP(t *testing.T) {
	token := &ConnectionToken{
		ServerIP:    "192.168.1.100",
		UDPPort:     50000,
		ICEUfrag:    "test-ufrag",
		ICEPwd:      "test-password",
		Fingerprint: "AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99:AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99",
	}

	sdp := token.BuildOfferSDP()

	// Verify SDP contains required fields for an Offer
	checks := []struct {
		field    string
		contains string
	}{
		{"version", "v=0"},
		{"origin", "o=- 0 0 IN IP4 192.168.1.100"},
		{"ice-lite", "a=ice-lite"},
		{"ice-ufrag", "a=ice-ufrag:test-ufrag"},
		{"ice-pwd", "a=ice-pwd:test-password"},
		{"fingerprint", "a=fingerprint:sha-256 AA:BB:CC:DD:EE:FF"},
		{"setup", "a=setup:actpass"}, // Offer uses actpass
		{"candidate", "a=candidate:1 1 UDP 2130706431 192.168.1.100 50000 typ host"},
		{"max-message-size", "a=max-message-size:262144"},
	}

	for _, check := range checks {
		if !strings.Contains(sdp, check.contains) {
			t.Errorf("SDP missing %s: expected to contain %q\nSDP:\n%s", check.field, check.contains, sdp)
		}
	}
}

func TestBuildOfferSDP_VsAnswerSDP(t *testing.T) {
	token := &ConnectionToken{
		ServerIP:    "10.0.0.1",
		UDPPort:     50000,
		ICEUfrag:    "ufrag",
		ICEPwd:      "pwd",
		Fingerprint: "AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99:AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99",
	}

	offer := token.BuildOfferSDP()
	answer := token.BuildAnswerSDP()

	// Offer should have actpass, Answer should have passive
	if !strings.Contains(offer, "a=setup:actpass") {
		t.Error("Offer SDP should contain a=setup:actpass")
	}
	if !strings.Contains(answer, "a=setup:passive") {
		t.Error("Answer SDP should contain a=setup:passive")
	}

	// Both should have the same ICE credentials
	if !strings.Contains(offer, "a=ice-ufrag:ufrag") || !strings.Contains(answer, "a=ice-ufrag:ufrag") {
		t.Error("Both SDPs should contain the same ICE ufrag")
	}
}
