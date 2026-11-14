// Package documentfile owns private, immutable source-file attachments stored
// in MySQL. It does not parse originals, send bytes to models or grant admins
// access to private files. The extracted/corrected text remains a resume version.
package documentfile

import (
	"context"
	"database/sql"
	"time"
)

const (
	MaxFileBytes  = 10 * 1024 * 1024
	MaxOwnerBytes = 100 * 1024 * 1024
	MaxJSONBytes  = 14 * 1024 * 1024
)

type Error struct {
	Status        int
	Code, Message string
}

func (e *Error) Error() string                    { return e.Code }
func fail(status int, code, message string) error { return &Error{status, code, message} }

type Metadata struct {
	ID              string    `json:"id"`
	ResumeVersionID string    `json:"resumeVersionId"`
	Filename        string    `json:"filename"`
	MediaType       string    `json:"mediaType"`
	SHA256          string    `json:"sha256"`
	ResumeTextHash  string    `json:"resumeTextHash"`
	Bytes           int       `json:"bytes"`
	Status          string    `json:"status"`
	CreatedAt       time.Time `json:"createdAt"`
}

type UploadInput struct {
	RequestID string `json:"requestId"`
	Filename  string `json:"filename"`
	Base64    string `json:"base64"`
	SHA256    string `json:"sha256,omitempty"`
}

// Store is the process-local FileStore boundary. The original remains private;
// Open rechecks current account/source ownership on every accepted read.
type Store interface {
	Put(context.Context, string, string, UploadInput) (Metadata, bool, error)
	Get(context.Context, string, string) (Metadata, error)
	Open(context.Context, string, string) (Metadata, []byte, error)
	Delete(context.Context, string, string) error
}

type Service struct{ DB *sql.DB }

var _ Store = (*Service)(nil)
