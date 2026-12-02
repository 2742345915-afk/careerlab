// Package account owns account credentials, expiring sessions and authentication
// rules. Transport cookies and the choice of persistence adapter live outside it.
package account

import "time"

const RecoveryCodeLifetime = 30 * 24 * time.Hour

type User struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
}

// Credential is a persistence record, never an HTTP response.
type Credential struct {
	Deleted       bool       `json:"deleted,omitempty"`
	DeletedAt     *time.Time `json:"deletedAt,omitempty"`
	ID            string     `json:"id"`
	Email         string     `json:"email"`
	Name          string     `json:"name"`
	Hash          string     `json:"hash"`
	Salt          string     `json:"salt"`
	EmailVerified bool       `json:"emailVerified,omitempty"`
}

func (c Credential) Public() User { return User{ID: c.ID, Email: c.Email, Name: c.Name} }

type Session struct {
	UserID    string    `json:"userId"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type RecoveryCode struct {
	Digest    string    `json:"digest"`
	CreatedAt time.Time `json:"createdAt"`
}

type EmailToken struct {
	Kind      string    `json:"kind"`
	Digest    string    `json:"digest"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
}

const (
	EmailTokenVerification     = "VERIFY_EMAIL"
	EmailTokenPasswordReset    = "PASSWORD_RESET"
	EmailVerificationLifetime  = 24 * time.Hour
	EmailPasswordResetLifetime = 30 * time.Minute
)

type Registration struct{ Email, Password, Name, InviteCode string }
type Login struct{ Email, Password string }
type Recovery struct{ Email, Code, Password string }

// Authentication is returned only after the session is durably committed. Token
// is sent once via a transport cookie; repositories receive only its digest.
type Authentication struct {
	User                     User
	Token                    string
	ExpiresAt                time.Time
	EmailVerificationToken   string
	PendingEmailVerification bool
}

type Error struct{ Code string }

func (e *Error) Error() string { return e.Code }

var (
	ErrInvalidAccount     = &Error{Code: "INVALID_ACCOUNT"}
	ErrUnavailableAccount = &Error{Code: "ACCOUNT_UNAVAILABLE"}
	ErrInvalidCredentials = &Error{Code: "INVALID_CREDENTIALS"}
	ErrInvalidRecovery    = &Error{Code: "INVALID_RECOVERY"}
	ErrEmailUnverified    = &Error{Code: "EMAIL_UNVERIFIED"}
	ErrUnauthenticated    = &Error{Code: "UNAUTHENTICATED"}
)
