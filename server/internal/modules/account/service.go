package account

import (
	"context"
	"strings"
	"time"
)

const SessionLifetime = 24 * time.Hour

type Service struct {
	repo Repository
	now  func() time.Time
}

var _ API = (*Service)(nil)

func New(repo Repository) *Service { return &Service{repo: repo, now: time.Now} }

func (s *Service) Register(ctx context.Context, input Registration) (Authentication, error) {
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	input.Name = strings.TrimSpace(input.Name)
	if !strings.Contains(input.Email, "@") || len(input.Email) > 254 ||
		len(input.Password) < 12 || len(input.Password) > 256 ||
		input.Name == "" || len([]rune(input.Name)) > 80 {
		return Authentication{}, ErrInvalidAccount
	}
	if err := ctx.Err(); err != nil {
		return Authentication{}, err
	}
	id, err := randomID("user")
	if err != nil {
		return Authentication{}, err
	}
	salt, err := randomID("salt")
	if err != nil {
		return Authentication{}, err
	}
	token, err := randomID("session")
	if err != nil {
		return Authentication{}, err
	}
	credential := Credential{ID: id, Email: input.Email, Name: input.Name, Salt: salt, Hash: derivePassword(input.Password, salt)}
	session := Session{UserID: id, ExpiresAt: s.now().UTC().Add(SessionLifetime)}
	err = s.repo.Update(ctx, func(tx Writer) error {
		if _, exists := tx.FindByEmail(input.Email); exists {
			return ErrUnavailableAccount
		}
		tx.SaveCredential(credential)
		tx.SaveSession(TokenDigest(token), session)
		return nil
	})
	if err != nil {
		return Authentication{}, err
	}
	return Authentication{User: credential.Public(), Token: token, ExpiresAt: session.ExpiresAt}, nil
}

func (s *Service) Login(ctx context.Context, input Login) (Authentication, error) {
	if len(input.Password) > 256 || len(input.Email) > 254 {
		return Authentication{}, ErrInvalidCredentials
	}
	var credential Credential
	err := s.repo.View(ctx, func(tx Reader) error {
		credential, _ = tx.FindByEmail(strings.ToLower(strings.TrimSpace(input.Email)))
		return nil
	})
	if err != nil {
		return Authentication{}, err
	}
	salt := credential.Salt
	if salt == "" {
		salt = "missing-account-constant-time"
	}
	hash := derivePassword(input.Password, salt)
	if credential.ID == "" || credential.Deleted || !equal(hash, credential.Hash) {
		return Authentication{}, ErrInvalidCredentials
	}
	token, err := randomID("session")
	if err != nil {
		return Authentication{}, err
	}
	session := Session{UserID: credential.ID, ExpiresAt: s.now().UTC().Add(SessionLifetime)}
	err = s.repo.Update(ctx, func(tx Writer) error {
		// Recheck the credential in the write transaction: a concurrent password
		// change/deletion must not permit a session from an obsolete password.
		current, exists := tx.FindByID(credential.ID)
		if !exists || current.Deleted || !equal(current.Hash, credential.Hash) || current.Salt != credential.Salt {
			return ErrInvalidCredentials
		}
		tx.SaveSession(TokenDigest(token), session)
		return nil
	})
	if err != nil {
		return Authentication{}, err
	}
	return Authentication{User: credential.Public(), Token: token, ExpiresAt: session.ExpiresAt}, nil
}

func (s *Service) Authenticate(ctx context.Context, token string) (User, error) {
	var user User
	err := s.repo.View(ctx, func(tx Reader) error {
		var err error
		user, err = ResolveSession(tx, token, s.now())
		return err
	})
	return user, err
}

// ResolveSession allows application use cases to authorize within their existing
// transaction, so there is no second read whose session status could be stale.
func ResolveSession(tx Reader, token string, now time.Time) (User, error) {
	if token == "" || len(token) > 512 {
		return User{}, ErrUnauthenticated
	}
	session, exists := tx.FindSession(TokenDigest(token))
	if !exists || !now.Before(session.ExpiresAt) {
		return User{}, ErrUnauthenticated
	}
	credential, exists := tx.FindByID(session.UserID)
	if !exists || credential.Deleted {
		return User{}, ErrUnauthenticated
	}
	return credential.Public(), nil
}

func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" || len(token) > 512 {
		return ErrUnauthenticated
	}
	return s.repo.Update(ctx, func(tx Writer) error {
		tx.DeleteSession(TokenDigest(token))
		return nil
	})
}

// ConfirmPassword verifies a fresh, explicit password before a destructive
// account operation. The caller must recheck this credential and the session
// inside its final write transaction; no password derivation holds SQL locks.
func (s *Service) ConfirmPassword(ctx context.Context, token, password string) (Credential, error) {
	if len(password) > 256 {
		return Credential{}, ErrInvalidCredentials
	}
	var credential Credential
	err := s.repo.View(ctx, func(tx Reader) error {
		u, err := ResolveSession(tx, token, s.now())
		if err != nil {
			return err
		}
		credential, _ = tx.FindByID(u.ID)
		return nil
	})
	if err != nil {
		return Credential{}, err
	}
	if credential.Deleted || !equal(derivePassword(password, credential.Salt), credential.Hash) {
		return Credential{}, ErrInvalidCredentials
	}
	if err = ctx.Err(); err != nil {
		return Credential{}, err
	}
	return credential, nil
}
