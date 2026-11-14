// Package memory owns explicitly confirmed private goals, preferences and
// reusable historical feedback. A proposal is never model-usable memory.
package memory

import (
	"context"
	"database/sql"
	"time"
)

type SourceRef struct {
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Version int    `json:"version"`
	TurnID  string `json:"turnId,omitempty"`
}
type SourceAccess interface {
	ValidateMemorySource(context.Context, string, SourceRef) error
}

// TransactionalSourceAccess is implemented by sources backed by the same
// database. It validates and locks authorization before memory receipts/rows,
// so a concurrent source revocation cannot be followed by a late private copy.
type TransactionalSourceAccess interface {
	ValidateMemorySourcesTx(context.Context, *sql.Tx, string, []SourceRef) error
}
type Service struct {
	DB      *sql.DB
	Sources SourceAccess
}
type Entry struct {
	ID                string      `json:"id"`
	OwnerID           string      `json:"ownerId"`
	Category          string      `json:"category"`
	Content           string      `json:"content"`
	State             string      `json:"state"`
	Version           int         `json:"version"`
	ConfirmedAt       *time.Time  `json:"confirmedAt"`
	AllowHistoryReuse bool        `json:"allowHistoryReuse"`
	CreatedAt         time.Time   `json:"createdAt"`
	UpdatedAt         time.Time   `json:"updatedAt"`
	Sources           []SourceRef `json:"sources"`
}
type Input struct {
	RequestID         string      `json:"requestId"`
	ExpectedVersion   int         `json:"expectedVersion"`
	Category          string      `json:"category"`
	Content           string      `json:"content"`
	Confirmed         bool        `json:"confirmed"`
	AllowHistoryReuse bool        `json:"allowHistoryReuse"`
	Sources           []SourceRef `json:"sources"`
}
type Command struct {
	RequestID         string `json:"requestId"`
	ExpectedVersion   int    `json:"expectedVersion"`
	Confirmed         bool   `json:"confirmed"`
	AllowHistoryReuse bool   `json:"allowHistoryReuse"`
	Content           string `json:"content,omitempty"`
}
type Summary struct {
	ID            string    `json:"id"`
	InterviewID   string    `json:"interviewId"`
	SourceVersion int       `json:"sourceVersion"`
	Content       string    `json:"content"`
	TurnIDs       []string  `json:"turnIds"`
	State         string    `json:"state"`
	Version       int       `json:"version"`
	UpdatedAt     time.Time `json:"updatedAt"`
}
type SummaryInput struct {
	RequestID       string   `json:"requestId"`
	ExpectedVersion int      `json:"expectedVersion"`
	SourceVersion   int      `json:"sourceVersion"`
	Content         string   `json:"content"`
	TurnIDs         []string `json:"turnIds"`
}
type Error struct {
	Status        int
	Code, Message string
}

func (e *Error) Error() string                    { return e.Code + ": " + e.Message }
func fail(status int, code, message string) error { return &Error{status, code, message} }
