// Package modelcredential stores account-owned encrypted model credentials.
// It never consults a global model API key or exposes secrets in public DTOs.
package modelcredential

import (
	"crypto/cipher"
	"database/sql"
	"time"
)

type Error struct {
	Status        int
	Code, Message string
}

func (e *Error) Error() string                    { return e.Code }
func fail(status int, code, message string) error { return &Error{status, code, message} }

type Provider struct {
	ID           string `json:"id"`
	Label        string `json:"label"`
	BaseURL      string `json:"baseURL"`
	DefaultModel string `json:"defaultModel"`
}
type PublicConfig struct {
	Configured bool       `json:"configured"`
	Provider   string     `json:"provider"`
	Model      string     `json:"model"`
	KeyHint    string     `json:"keyHint"`
	Version    int64      `json:"version"`
	UpdatedAt  *time.Time `json:"updatedAt,omitempty"`
	Providers  []Provider `json:"providers"`
}
type PutInput struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	APIKey   string `json:"apiKey"`
}

// Credential is returned only through the authenticated internal service route.
// Do not log, persist in core payloads, or include this DTO in model run metadata.
type Credential struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	BaseURL  string `json:"baseURL"`
	APIKey   string `json:"apiKey"`
	Version  int64  `json:"version"`
}
type Options struct {
	EncryptionKey string
	// PreviousEncryptionKey enables a controlled key rotation window. Values
	// decrypted with this key are re-encrypted with EncryptionKey on Resolve.
	PreviousEncryptionKey string
	ServiceToken          string
	// Only explicit Go test configuration may supply loopback fixture URLs.
	// No production environment variable populates this map.
	ProviderBaseURLs map[string]string
}
type Service struct {
	DB        *sql.DB
	aead      cipher.AEAD
	previous  cipher.AEAD
	providers []Provider
}
