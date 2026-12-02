package modelcredential

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"testing"
)

func testOptions() Options {
	return Options{EncryptionKey: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x4b}, 32)), ServiceToken: "fixture-private-service-token"}
}

func TestCredentialEncryptionBindsOwnerProviderAndVersion(t *testing.T) {
	s := NewService(nil, testOptions())
	if s.aead == nil {
		t.Fatal("valid master key did not initialize AES-GCM")
	}
	nonce := bytes.Repeat([]byte{1}, s.aead.NonceSize())
	secret := []byte("fixture-private-api-key")
	sealed := s.aead.Seal(nil, nonce, secret, aad("owner-a", "OPENAI", 3))
	for _, tc := range []struct {
		owner, provider string
		version         int64
	}{{"owner-b", "OPENAI", 3}, {"owner-a", "DEEPSEEK", 3}, {"owner-a", "OPENAI", 4}} {
		if _, err := s.aead.Open(nil, nonce, sealed, aad(tc.owner, tc.provider, tc.version)); err == nil {
			t.Fatal("credential accepted changed owner/provider/version")
		}
	}
	sealed[0] ^= 1
	if _, err := s.aead.Open(nil, nonce, sealed, aad("owner-a", "OPENAI", 3)); err == nil {
		t.Fatal("tampered ciphertext authenticated")
	}
}

func TestCredentialEncryptionKeyRotation(t *testing.T) {
	oldOptions := testOptions()
	oldService := NewService(nil, oldOptions)
	secret := []byte("fixture-private-api-key")
	nonce, ciphertext, err := oldService.encrypt("owner-a", "OPENAI", 7, secret)
	if err != nil {
		t.Fatal("encrypt with old key", err)
	}
	newOptions := testOptions()
	newOptions.EncryptionKey = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x6d}, 32))
	newOptions.PreviousEncryptionKey = oldOptions.EncryptionKey
	newService := NewService(nil, newOptions)
	plain, usedPrevious, err := newService.decrypt("owner-a", "OPENAI", 7, nonce, ciphertext)
	if err != nil || !usedPrevious || !bytes.Equal(plain, secret) {
		t.Fatal("previous key did not decrypt the credential", err)
	}
	rotatedNonce, rotatedCiphertext, err := newService.encrypt("owner-a", "OPENAI", 7, plain)
	if err != nil {
		t.Fatal("encrypt with new key", err)
	}
	if bytes.Equal(nonce, rotatedNonce) || bytes.Equal(ciphertext, rotatedCiphertext) {
		t.Fatal("rotation reused nonce or ciphertext")
	}
	if _, _, err = oldService.decrypt("owner-a", "OPENAI", 7, rotatedNonce, rotatedCiphertext); err == nil {
		t.Fatal("old key decrypted the rotated credential")
	}
	opened, usedPrevious, err := NewService(nil, testOptionsWithKey(newOptions.EncryptionKey)).decrypt("owner-a", "OPENAI", 7, rotatedNonce, rotatedCiphertext)
	if err != nil || usedPrevious || !bytes.Equal(opened, secret) {
		t.Fatal("new key did not decrypt the rotated credential with the same version", err)
	}
	wrongOptions := newOptions
	wrongOptions.PreviousEncryptionKey = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x7c}, 32))
	if _, _, err = NewService(nil, wrongOptions).decrypt("owner-a", "OPENAI", 7, nonce, ciphertext); err == nil {
		t.Fatal("incorrect previous key decrypted the credential")
	}
}

func TestRotateAllRequiresDistinctKeys(t *testing.T) {
	options := testOptions()
	service := NewService(nil, options)
	if _, err := service.RotateAll(context.Background()); !errors.Is(err, errRotationKeysRequired) {
		t.Fatalf("rotation without previous key returned %v", err)
	}
	options.PreviousEncryptionKey = options.EncryptionKey
	service = NewService(nil, options)
	if _, err := service.RotateAll(context.Background()); !errors.Is(err, errRotationKeysRequired) {
		t.Fatalf("rotation with identical keys returned %v", err)
	}
	options.PreviousEncryptionKey = "invalid-key"
	service = NewService(nil, options)
	if _, err := service.RotateAll(context.Background()); !errors.Is(err, errRotationKeysRequired) {
		t.Fatalf("rotation with invalid previous key returned %v", err)
	}
	options.PreviousEncryptionKey = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x6d}, 32))
	service = NewService(nil, options)
	if _, err := service.RotateAll(context.Background()); errors.Is(err, errRotationKeysRequired) {
		t.Fatalf("rotation rejected distinct keys: %v", err)
	} else {
		var serviceErr *Error
		if !errors.As(err, &serviceErr) || serviceErr.Code != "MODEL_CONFIG_UNAVAILABLE" {
			t.Fatalf("distinct keys passed validation but returned unexpected error: %v", err)
		}
	}
}

func testOptionsWithKey(key string) Options {
	options := testOptions()
	options.EncryptionKey = key
	return options
}

func TestCredentialDefaultsAndLoopbackOnlyTestOverrides(t *testing.T) {
	s := NewService(nil, testOptions())
	if len(s.providers) != 3 {
		t.Fatal("provider allowlist changed")
	}
	for _, p := range s.providers {
		if p.BaseURL[:8] != "https://" || p.DefaultModel == "" {
			t.Fatal("non-HTTPS default provider")
		}
	}
	for _, raw := range []string{"https://example.com/v1", "http://127.0.0.1.evil.test/v1", "http://user:secret@127.0.0.1/v1", "http://127.0.0.1/v1?key=x", "file:///tmp/key", ""} {
		options := testOptions()
		options.ProviderBaseURLs = map[string]string{"OPENAI": raw}
		if NewService(nil, options).aead != nil {
			t.Fatal("unsafe test override enabled")
		}
	}
	options := testOptions()
	options.ProviderBaseURLs = map[string]string{"OPENAI": "http://127.0.0.1:12345/v1"}
	s = NewService(nil, options)
	if s.aead == nil || s.providers[0].BaseURL != "http://127.0.0.1:12345/v1" {
		t.Fatal("explicit loopback fixture override unavailable")
	}
	for _, raw := range []string{"", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 31)), "not-base64"} {
		options = testOptions()
		options.EncryptionKey = raw
		if NewService(nil, options).aead != nil {
			t.Fatal("missing/invalid master key did not close module")
		}
	}
}
