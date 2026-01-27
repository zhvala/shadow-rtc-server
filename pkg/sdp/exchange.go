package sdp

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ConnectionToken contains server connection information
type ConnectionToken struct {
	Version     uint8  `json:"v"`              // Protocol version
	ServerIP    string `json:"ip"`             // Server public IP
	UDPPort     uint16 `json:"port"`           // UDP port
	TCPPort     uint16 `json:"tcpport,omitempty"` // TCP port (0 means not supported)
	ICEUfrag    string `json:"ufrag"`          // ICE username fragment
	ICEPwd      string `json:"pwd"`            // ICE password
	Fingerprint string `json:"fp"`             // DTLS fingerprint
	PSKHash     string `json:"psk,omitempty"`  // PSK hash (SHA256)
	SNI         string `json:"sni,omitempty"`  // SNI masquerade domain
	Timestamp   int64  `json:"ts"`             // Creation timestamp
}

// HashPSK computes SHA256 hash of PSK
func HashPSK(psk string) string {
	if psk == "" {
		return ""
	}
	hash := sha256.Sum256([]byte(psk))
	return hex.EncodeToString(hash[:])
}

// VerifyPSK validates if PSK matches
func (t *ConnectionToken) VerifyPSK(psk string) bool {
	if t.PSKHash == "" {
		return true // Server has no PSK set
	}
	return t.PSKHash == HashPSK(psk)
}

// ComputeFingerprint computes SHA-256 fingerprint of certificate
// Returns format: "XX:XX:XX:..." (uppercase hex, colon-separated)
func ComputeFingerprint(cert []byte) string {
	hash := sha256.Sum256(cert)
	hexStr := strings.ToUpper(hex.EncodeToString(hash[:]))

	// Insert colon between every two characters
	var parts []string
	for i := 0; i < len(hexStr); i += 2 {
		parts = append(parts, hexStr[i:i+2])
	}
	return strings.Join(parts, ":")
}

// VerifyFingerprint validates if certificate fingerprint matches
func (t *ConnectionToken) VerifyFingerprint(cert []byte) bool {
	if t.Fingerprint == "" {
		return false // Fingerprint is required
	}
	computed := ComputeFingerprint(cert)
	return t.Fingerprint == computed
}

// Encode encodes Token to Base64 URL-safe string
func (t *ConnectionToken) Encode() (string, error) {
	data, err := json.Marshal(t)
	if err != nil {
		return "", fmt.Errorf("marshal token: %w", err)
	}
	return base64.URLEncoding.EncodeToString(data), nil
}

// DecodeToken decodes a Token
func DecodeToken(s string) (*ConnectionToken, error) {
	data, err := base64.URLEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("decode base64: %w", err)
	}

	var token ConnectionToken
	if err := json.Unmarshal(data, &token); err != nil {
		return nil, fmt.Errorf("unmarshal token: %w", err)
	}

	return &token, nil
}

// IsExpired checks if Token has expired
func (t *ConnectionToken) IsExpired(ttlHours int) bool {
	created := time.Unix(t.Timestamp, 0)
	return time.Since(created) > time.Duration(ttlHours)*time.Hour
}

// BuildAnswerSDP builds SDP Answer from Token
func (t *ConnectionToken) BuildAnswerSDP() string {
	// Base SDP (UDP candidate)
	sdp := fmt.Sprintf(`v=0
o=- 0 0 IN IP4 %s
s=-
t=0 0
a=group:BUNDLE 0
a=ice-lite
m=application 9 UDP/DTLS/SCTP webrtc-datachannel
c=IN IP4 %s
a=ice-ufrag:%s
a=ice-pwd:%s
a=fingerprint:sha-256 %s
a=setup:passive
a=mid:0
a=sctp-port:5000
a=candidate:1 1 UDP 2130706431 %s %d typ host
`,
		t.ServerIP,
		t.ServerIP,
		t.ICEUfrag,
		t.ICEPwd,
		t.Fingerprint,
		t.ServerIP,
		t.UDPPort,
	)

	// If TCP is enabled, add TCP candidate (lower priority than UDP)
	if t.TCPPort > 0 {
		sdp += fmt.Sprintf("a=candidate:2 1 TCP 2130706175 %s %d typ host tcptype passive\n",
			t.ServerIP, t.TCPPort)
	}

	return sdp
}

// BuildOfferSDP builds SDP Offer from Token (used when client acts as answerer)
// Server acts as offerer, client needs to parse this Offer and create Answer
func (t *ConnectionToken) BuildOfferSDP() string {
	// Base SDP (UDP candidate)
	sdp := fmt.Sprintf(`v=0
o=- 0 0 IN IP4 %s
s=-
t=0 0
a=group:BUNDLE 0
a=ice-lite
m=application 9 UDP/DTLS/SCTP webrtc-datachannel
c=IN IP4 %s
a=ice-ufrag:%s
a=ice-pwd:%s
a=fingerprint:sha-256 %s
a=setup:actpass
a=mid:0
a=sctp-port:5000
a=max-message-size:262144
a=candidate:1 1 UDP 2130706431 %s %d typ host
`,
		t.ServerIP,
		t.ServerIP,
		t.ICEUfrag,
		t.ICEPwd,
		t.Fingerprint,
		t.ServerIP,
		t.UDPPort,
	)

	// If TCP is enabled, add TCP candidate (lower priority than UDP)
	if t.TCPPort > 0 {
		sdp += fmt.Sprintf("a=candidate:2 1 TCP 2130706175 %s %d typ host tcptype passive\n",
			t.ServerIP, t.TCPPort)
	}

	return sdp
}
