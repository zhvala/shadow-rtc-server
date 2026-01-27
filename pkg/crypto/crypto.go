package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strconv"
	"time"
)

const (
	// NonceSize is the AES-GCM nonce size in bytes
	NonceSize = 12
	// TimestampWindow is the valid time window for timestamps in seconds
	TimestampWindow = 300 // 5 minutes
)

// DeriveKey derives a 32-byte key from a PSK for AES-256 encryption
func DeriveKey(psk string) []byte {
	hash := sha256.Sum256([]byte(psk))
	return hash[:]
}

// SignRequest generates a request signature using HMAC-SHA256
// signature = HMAC-SHA256(timestamp, PSK)
func SignRequest(timestamp int64, psk string) string {
	key := DeriveKey(psk)
	h := hmac.New(sha256.New, key)
	h.Write([]byte(strconv.FormatInt(timestamp, 10)))
	return hex.EncodeToString(h.Sum(nil))
}

// VerifySignature validates a request signature
func VerifySignature(timestamp int64, signature string, psk string) bool {
	expected := SignRequest(timestamp, psk)
	return hmac.Equal([]byte(expected), []byte(signature))
}

// ValidateTimestamp checks if a timestamp is within the valid window
func ValidateTimestamp(timestamp int64) bool {
	now := time.Now().Unix()
	diff := now - timestamp
	if diff < 0 {
		diff = -diff
	}
	return diff <= TimestampWindow
}

// Encrypt encrypts data using AES-256-GCM
// Returns: base64(nonce + ciphertext + tag)
func Encrypt(plaintext []byte, psk string) (string, error) {
	key := DeriveKey(psk)

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("create cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("create GCM: %w", err)
	}

	nonce := make([]byte, NonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}

	// GCM's Seal returns both ciphertext and tag combined
	ciphertext := gcm.Seal(nil, nonce, plaintext, nil)

	// Combine: nonce + ciphertext + tag
	result := make([]byte, NonceSize+len(ciphertext))
	copy(result[:NonceSize], nonce)
	copy(result[NonceSize:], ciphertext)

	return base64.StdEncoding.EncodeToString(result), nil
}

// Decrypt decrypts data using AES-256-GCM
func Decrypt(encrypted string, psk string) ([]byte, error) {
	data, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		return nil, fmt.Errorf("decode base64: %w", err)
	}

	if len(data) < NonceSize+16 { // Minimum: nonce + 16-byte tag
		return nil, fmt.Errorf("invalid ciphertext length")
	}

	key := DeriveKey(psk)

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create GCM: %w", err)
	}

	nonce := data[:NonceSize]
	ciphertext := data[NonceSize:]

	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, fmt.Errorf("decrypt: %w", err)
	}

	return plaintext, nil
}
