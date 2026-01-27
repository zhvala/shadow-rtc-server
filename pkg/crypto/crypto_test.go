package crypto

import (
	"testing"
	"time"
)

func TestDeriveKey(t *testing.T) {
	key := DeriveKey("test-psk")
	if len(key) != 32 {
		t.Errorf("DeriveKey should return 32 bytes, got %d", len(key))
	}

	// 相同 PSK 应该产生相同的密钥
	key2 := DeriveKey("test-psk")
	for i := range key {
		if key[i] != key2[i] {
			t.Error("DeriveKey should be deterministic")
			break
		}
	}
}

func TestSignRequest(t *testing.T) {
	psk := "my-secret-key"
	timestamp := time.Now().Unix()

	sig := SignRequest(timestamp, psk)
	if sig == "" {
		t.Error("SignRequest should return non-empty signature")
	}

	// 签名应该是 64 字符的十六进制字符串
	if len(sig) != 64 {
		t.Errorf("Signature should be 64 hex chars, got %d", len(sig))
	}
}

func TestVerifySignature(t *testing.T) {
	psk := "my-secret-key"
	timestamp := time.Now().Unix()

	sig := SignRequest(timestamp, psk)

	// 正确的签名应该验证通过
	if !VerifySignature(timestamp, sig, psk) {
		t.Error("Valid signature should verify successfully")
	}

	// 错误的 PSK 应该验证失败
	if VerifySignature(timestamp, sig, "wrong-psk") {
		t.Error("Wrong PSK should fail verification")
	}

	// 错误的时间戳应该验证失败
	if VerifySignature(timestamp+1, sig, psk) {
		t.Error("Wrong timestamp should fail verification")
	}

	// 错误的签名应该验证失败
	if VerifySignature(timestamp, "invalid-signature", psk) {
		t.Error("Invalid signature should fail verification")
	}
}

func TestValidateTimestamp(t *testing.T) {
	now := time.Now().Unix()

	// 当前时间应该有效
	if !ValidateTimestamp(now) {
		t.Error("Current timestamp should be valid")
	}

	// 1分钟前应该有效
	if !ValidateTimestamp(now - 60) {
		t.Error("1 minute ago should be valid")
	}

	// 4分钟前应该有效
	if !ValidateTimestamp(now - 240) {
		t.Error("4 minutes ago should be valid")
	}

	// 6分钟前应该无效
	if ValidateTimestamp(now - 360) {
		t.Error("6 minutes ago should be invalid")
	}

	// 未来1分钟应该有效
	if !ValidateTimestamp(now + 60) {
		t.Error("1 minute in future should be valid")
	}

	// 未来6分钟应该无效
	if ValidateTimestamp(now + 360) {
		t.Error("6 minutes in future should be invalid")
	}
}

func TestEncryptDecrypt(t *testing.T) {
	psk := "my-secret-key"
	plaintext := []byte("Hello, World! This is a test message.")

	// 加密
	encrypted, err := Encrypt(plaintext, psk)
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}

	if encrypted == "" {
		t.Error("Encrypted should not be empty")
	}

	// 解密
	decrypted, err := Decrypt(encrypted, psk)
	if err != nil {
		t.Fatalf("Decrypt failed: %v", err)
	}

	if string(decrypted) != string(plaintext) {
		t.Errorf("Decrypted != plaintext: got %q, want %q", decrypted, plaintext)
	}
}

func TestDecrypt_WrongPSK(t *testing.T) {
	psk := "my-secret-key"
	wrongPsk := "wrong-key"
	plaintext := []byte("Secret message")

	encrypted, err := Encrypt(plaintext, psk)
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}

	// 用错误的 PSK 解密应该失败
	_, err = Decrypt(encrypted, wrongPsk)
	if err == nil {
		t.Error("Decrypt with wrong PSK should fail")
	}
}

func TestDecrypt_InvalidData(t *testing.T) {
	psk := "my-secret-key"

	// 无效的 base64
	_, err := Decrypt("not-valid-base64!!!", psk)
	if err == nil {
		t.Error("Invalid base64 should fail")
	}

	// 太短的数据
	_, err = Decrypt("YWJj", psk) // "abc" in base64
	if err == nil {
		t.Error("Too short data should fail")
	}
}

func TestEncrypt_Randomness(t *testing.T) {
	psk := "my-secret-key"
	plaintext := []byte("Same message")

	// 相同的明文应该产生不同的密文（因为随机 nonce）
	encrypted1, _ := Encrypt(plaintext, psk)
	encrypted2, _ := Encrypt(plaintext, psk)

	if encrypted1 == encrypted2 {
		t.Error("Same plaintext should produce different ciphertext (random nonce)")
	}

	// 但两者都应该能正确解密
	decrypted1, _ := Decrypt(encrypted1, psk)
	decrypted2, _ := Decrypt(encrypted2, psk)

	if string(decrypted1) != string(plaintext) || string(decrypted2) != string(plaintext) {
		t.Error("Both should decrypt to the same plaintext")
	}
}
