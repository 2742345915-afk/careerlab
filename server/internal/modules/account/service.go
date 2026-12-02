package account

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"time"
)

const SessionLifetime = 24 * time.Hour

type Service struct {
	repo                     Repository
	now                      func() time.Time
	requireEmailVerification bool
}

var _ API = (*Service)(nil)

func New(repo Repository) *Service { return &Service{repo: repo, now: time.Now} }

func NewWithOptions(repo Repository, requireEmailVerification bool) *Service {
	return &Service{repo: repo, now: time.Now, requireEmailVerification: requireEmailVerification}
}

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
	credential := Credential{ID: id, Email: input.Email, Name: input.Name, Salt: salt, Hash: derivePassword(input.Password, salt), EmailVerified: !s.requireEmailVerification}
	var token, verificationToken string
	var session Session
	var verification EmailToken
	if s.requireEmailVerification {
		verificationToken, err = newToken()
		if err != nil {
			return Authentication{}, err
		}
		verification = EmailToken{Kind: EmailTokenVerification, Digest: TokenDigest(verificationToken), CreatedAt: s.now().UTC(), ExpiresAt: s.now().UTC().Add(EmailVerificationLifetime)}
	} else {
		token, err = randomID("session")
		if err != nil {
			return Authentication{}, err
		}
		session = Session{UserID: id, ExpiresAt: s.now().UTC().Add(SessionLifetime)}
	}
	err = s.repo.Update(ctx, func(tx Writer) error {
		if _, exists := tx.FindByEmail(input.Email); exists {
			return ErrUnavailableAccount
		}
		tx.SaveCredential(credential)
		if token != "" {
			tx.SaveSession(TokenDigest(token), session)
		}
		if verificationToken != "" {
			tx.SaveEmailToken(credential.ID, verification)
		}
		return nil
	})
	if err != nil {
		return Authentication{}, err
	}
	return Authentication{User: credential.Public(), Token: token, ExpiresAt: session.ExpiresAt, EmailVerificationToken: verificationToken}, nil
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
	if s.requireEmailVerification && !credential.EmailVerified {
		return Authentication{}, ErrEmailUnverified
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

// IssueEmailToken returns no token for unknown, deleted, already verified, or
// otherwise ineligible accounts. HTTP callers still send the same generic
// message for both token-bearing and token-free requests.
func (s *Service) IssueEmailToken(ctx context.Context, email, kind string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if !strings.Contains(email, "@") || len(email) > 254 || (kind != EmailTokenVerification && kind != EmailTokenPasswordReset) {
		return "", ErrInvalidRecovery
	}
	var credential Credential
	if err := s.repo.View(ctx, func(tx Reader) error { credential, _ = tx.FindByEmail(email); return nil }); err != nil {
		return "", err
	}
	if credential.ID == "" || credential.Deleted || (kind == EmailTokenVerification && credential.EmailVerified) || (kind == EmailTokenPasswordReset && !credential.EmailVerified) {
		return "", nil
	}
	token, err := newToken()
	if err != nil {
		return "", err
	}
	lifetime := EmailPasswordResetLifetime
	if kind == EmailTokenVerification {
		lifetime = EmailVerificationLifetime
	}
	record := EmailToken{Kind: kind, Digest: TokenDigest(token), CreatedAt: s.now().UTC(), ExpiresAt: s.now().UTC().Add(lifetime)}
	err = s.repo.Update(ctx, func(tx Writer) error {
		current, exists := tx.FindByEmail(email)
		if !exists || current.ID != credential.ID || current.Deleted || current.Hash != credential.Hash || current.EmailVerified != credential.EmailVerified {
			return ErrInvalidRecovery
		}
		if kind == EmailTokenVerification && current.EmailVerified || kind == EmailTokenPasswordReset && !current.EmailVerified {
			return ErrInvalidRecovery
		}
		tx.SaveEmailToken(current.ID, record)
		return nil
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

func (s *Service) VerifyEmailToken(ctx context.Context, token string) error {
	if len(token) < 32 || len(token) > 128 {
		return ErrInvalidRecovery
	}
	digest := TokenDigest(token)
	return s.repo.Update(ctx, func(tx Writer) error {
		credential, record, exists := tx.FindEmailTokenByDigest(digest, EmailTokenVerification)
		if !exists || credential.Deleted || !s.now().UTC().Before(record.ExpiresAt) || !equal(record.Digest, digest) {
			return ErrInvalidRecovery
		}
		credential.EmailVerified = true
		tx.SaveCredential(credential)
		tx.DeleteEmailToken(credential.ID, EmailTokenVerification)
		return nil
	})
}

func (s *Service) ResetPasswordWithEmailToken(ctx context.Context, token, password string) error {
	if len(token) < 32 || len(token) > 128 || len(password) < 12 || len(password) > 256 {
		return ErrInvalidRecovery
	}
	salt, err := randomID("salt")
	if err != nil {
		return err
	}
	hash := derivePassword(password, salt)
	digest := TokenDigest(token)
	return s.repo.Update(ctx, func(tx Writer) error {
		credential, record, exists := tx.FindEmailTokenByDigest(digest, EmailTokenPasswordReset)
		if !exists || credential.Deleted || !credential.EmailVerified || !s.now().UTC().Before(record.ExpiresAt) || !equal(record.Digest, digest) {
			return ErrInvalidRecovery
		}
		credential.Salt, credential.Hash = salt, hash
		tx.SaveCredential(credential)
		tx.DeleteEmailToken(credential.ID, EmailTokenPasswordReset)
		tx.DeleteRecoveryCode(credential.ID)
		tx.DeleteSessionsByUser(credential.ID)
		return nil
	})
}

func newToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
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

// CreateRecoveryCode issues a self-held, one-time credential. Only its digest is
// persisted, and the plaintext is returned only after the write commits.
func (s *Service) CreateRecoveryCode(ctx context.Context, token, password string) (string, error) {
	proof, err := s.ConfirmPassword(ctx, token, password)
	if err != nil {
		return "", err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	code := base64.RawURLEncoding.EncodeToString(raw)
	record := RecoveryCode{Digest: TokenDigest(code), CreatedAt: s.now().UTC()}
	err = s.repo.Update(ctx, func(tx Writer) error {
		user, err := ResolveSession(tx, token, s.now())
		if err != nil || user.ID != proof.ID {
			return ErrInvalidCredentials
		}
		current, exists := tx.FindByID(proof.ID)
		if !exists || current.Deleted || current.Hash != proof.Hash || current.Salt != proof.Salt {
			return ErrInvalidCredentials
		}
		tx.SaveRecoveryCode(proof.ID, record)
		return nil
	})
	if err != nil {
		return "", err
	}
	return code, nil
}

// Recover rotates the password and consumes the recovery code in one repository
// transaction. Existing sessions are revoked in that same commit.
func (s *Service) Recover(ctx context.Context, input Recovery) error {
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	if !strings.Contains(input.Email, "@") || len(input.Email) > 254 ||
		len(input.Code) < 32 || len(input.Code) > 128 ||
		len(input.Password) < 12 || len(input.Password) > 256 {
		return ErrInvalidRecovery
	}
	var credential Credential
	var record RecoveryCode
	var exists bool
	if err := s.repo.View(ctx, func(tx Reader) error {
		credential, record, exists = tx.FindRecoveryCode(input.Email)
		return nil
	}); err != nil {
		return err
	}
	newSalt, err := randomID("salt")
	if err != nil {
		return err
	}
	newCredentialHash := derivePassword(input.Password, newSalt)
	if !exists || credential.Deleted || !equal(TokenDigest(input.Code), record.Digest) {
		return ErrInvalidRecovery
	}
	err = s.repo.Update(ctx, func(tx Writer) error {
		current, currentRecord, ok := tx.FindRecoveryCode(input.Email)
		if !ok || current.ID != credential.ID || current.Deleted || current.Hash != credential.Hash || current.Salt != credential.Salt ||
			!s.now().UTC().Before(currentRecord.CreatedAt.Add(RecoveryCodeLifetime)) ||
			!equal(currentRecord.Digest, record.Digest) || !equal(TokenDigest(input.Code), currentRecord.Digest) {
			return ErrInvalidRecovery
		}
		current.Salt = newSalt
		current.Hash = newCredentialHash
		tx.SaveCredential(current)
		tx.DeleteRecoveryCode(current.ID)
		tx.DeleteSessionsByUser(current.ID)
		return nil
	})
	return err
}
