package transport

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"shadow-rtc-server/pkg/crypto"
)

// FetchToken retrieves a Token from the server
// serverAddr: Server address (e.g., "192.168.1.100:8080")
// psk: Pre-shared key
func FetchToken(serverAddr string, psk string) (string, error) {
	// Generate timestamp and signature
	timestamp := time.Now().Unix()
	signature := crypto.SignRequest(timestamp, psk)

	// Create request
	url := fmt.Sprintf("http://%s/token", serverAddr)
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}

	// Add authentication headers
	req.Header.Set("X-Timestamp", strconv.FormatInt(timestamp, 10))
	req.Header.Set("X-Signature", signature)

	// Send request
	client := &http.Client{
		Timeout: 30 * time.Second,
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("send request: %w", err)
	}
	defer resp.Body.Close()

	// Read response
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read response: %w", err)
	}

	// Check status code
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("server returned %d: %s", resp.StatusCode, string(body))
	}

	// Decrypt Token
	decrypted, err := crypto.Decrypt(string(body), psk)
	if err != nil {
		return "", fmt.Errorf("decrypt token: %w", err)
	}

	return string(decrypted), nil
}

# Additional configuration added

# Modified at 2026-01-28T07:45:26.450035

# Additional configuration added


# Modified at 2026-01-28T07:48:32.043252

# Additional configuration added
