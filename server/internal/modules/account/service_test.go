package account

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type testState struct {
	users       map[string]Credential
	sessions    map[string]Session
	recovery    map[string]RecoveryCode
	emailTokens map[string]EmailToken
}

func (s testState) FindByEmail(email string) (Credential, bool) {
	for _, u := range s.users {
		if u.Email == email {
			return u, true
		}
	}
	return Credential{}, false
}
func (s testState) FindByID(id string) (Credential, bool) { u, ok := s.users[id]; return u, ok }
func (s testState) FindSession(hash string) (Session, bool) {
	v, ok := s.sessions[hash]
	return v, ok
}
func (s testState) FindRecoveryCode(email string) (Credential, RecoveryCode, bool) {
	for id, user := range s.users {
		if user.Email == email {
			code, ok := s.recovery[id]
			return user, code, ok && !user.Deleted
		}
	}
	return Credential{}, RecoveryCode{}, false
}
func (s testState) FindEmailTokenByDigest(digest, kind string) (Credential, EmailToken, bool) {
	for key, token := range s.emailTokens {
		if token.Digest == digest && token.Kind == kind {
			return s.users[strings.SplitN(key, "\x00", 2)[0]], token, true
		}
	}
	return Credential{}, EmailToken{}, false
}
func (s testState) SaveCredential(c Credential)                   { s.users[c.ID] = c }
func (s testState) SaveSession(hash string, session Session)      { s.sessions[hash] = session }
func (s testState) DeleteSession(hash string)                     { delete(s.sessions, hash) }
func (s testState) SaveRecoveryCode(id string, code RecoveryCode) { s.recovery[id] = code }
func (s testState) DeleteRecoveryCode(id string)                  { delete(s.recovery, id) }
func (s testState) DeleteSessionsByUser(id string) {
	for hash, session := range s.sessions {
		if session.UserID == id {
			delete(s.sessions, hash)
		}
	}
}
func (s testState) SaveEmailToken(id string, token EmailToken) {
	if s.emailTokens == nil {
		s.emailTokens = map[string]EmailToken{}
	}
	s.emailTokens[id+"\x00"+token.Kind] = token
}
func (s testState) DeleteEmailToken(id, kind string) { delete(s.emailTokens, id+"\x00"+kind) }

type testRepository struct {
	mu         sync.Mutex
	state      testState
	readError  error
	writeError error
}

func newTestRepository() *testRepository {
	return &testRepository{state: testState{users: map[string]Credential{}, sessions: map[string]Session{}, recovery: map[string]RecoveryCode{}, emailTokens: map[string]EmailToken{}}}
}
func (r *testRepository) View(ctx context.Context, fn func(Reader) error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.readError != nil {
		return r.readError
	}
	return fn(r.state)
}
func (r *testRepository) Update(ctx context.Context, fn func(Writer) error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	next := testState{users: map[string]Credential{}, sessions: map[string]Session{}, recovery: map[string]RecoveryCode{}, emailTokens: map[string]EmailToken{}}
	for id, user := range r.state.users {
		next.users[id] = user
	}
	for hash, session := range r.state.sessions {
		next.sessions[hash] = session
	}
	for id, code := range r.state.recovery {
		next.recovery[id] = code
	}
	for id, token := range r.state.emailTokens {
		next.emailTokens[id] = token
	}
	if err := fn(next); err != nil {
		return err
	}
	if r.writeError != nil {
		return r.writeError
	}
	r.state = next
	return nil
}

func TestPersistenceFailureDoesNotIssueAccountOrSession(t *testing.T) {
	repo := newTestRepository()
	service := New(repo)
	storageFailure := errors.New("commit failed")
	repo.writeError = storageFailure
	result, err := service.Register(context.Background(), Registration{Email: "Alice@example.test", Name: "Alice", Password: "correct-horse-battery-123"})
	if !errors.Is(err, storageFailure) || result.Token != "" || result.User.ID != "" {
		t.Fatalf("commit failure leaked authentication: result=%+v err=%v", result, err)
	}
	if len(repo.state.users) != 0 || len(repo.state.sessions) != 0 {
		t.Fatal("registration was partially committed")
	}
	repo.writeError = nil
	auth, err := service.Register(context.Background(), Registration{Email: "Alice@example.test", Name: "Alice", Password: "correct-horse-battery-123"})
	if err != nil {
		t.Fatal(err)
	}
	repo.writeError = storageFailure
	result, err = service.Login(context.Background(), Login{Email: auth.User.Email, Password: "correct-horse-battery-123"})
	if !errors.Is(err, storageFailure) || result.Token != "" || len(repo.state.sessions) != 1 {
		t.Fatalf("failed login commit issued a session: result=%+v err=%v", result, err)
	}
	if err := service.Logout(context.Background(), auth.Token); !errors.Is(err, storageFailure) {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(context.Background(), auth.Token); err != nil {
		t.Fatal("failed revocation must not pretend it committed")
	}
}

func TestConcurrentRegistrationAndExpiringRevokedSessions(t *testing.T) {
	repo := newTestRepository()
	service := New(repo)
	now := time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return now }
	type attempt struct {
		auth Authentication
		err  error
	}
	results := make(chan attempt, 2)
	for _, email := range []string{"Alice@example.test", " alice@EXAMPLE.test "} {
		go func(email string) {
			a, err := service.Register(context.Background(), Registration{Email: email, Name: " Alice ", Password: "correct-horse-battery-123"})
			results <- attempt{a, err}
		}(email)
	}
	var auth Authentication
	success, conflict := 0, 0
	for i := 0; i < 2; i++ {
		r := <-results
		if r.err == nil {
			success++
			auth = r.auth
		} else if errors.Is(r.err, ErrUnavailableAccount) {
			conflict++
		} else {
			t.Fatal(r.err)
		}
	}
	if success != 1 || conflict != 1 || len(repo.state.users) != 1 || len(repo.state.sessions) != 1 {
		t.Fatal("duplicate normalized email created multiple users or sessions")
	}
	if auth.User.Email != "alice@example.test" || auth.User.Name != "Alice" {
		t.Fatal(auth.User)
	}
	if _, exists := repo.state.sessions[auth.Token]; exists {
		t.Fatal("raw token persisted")
	}
	if _, err := service.Authenticate(context.Background(), auth.Token); err != nil {
		t.Fatal(err)
	}
	now = auth.ExpiresAt
	if _, err := service.Authenticate(context.Background(), auth.Token); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("session valid at exact expiry", err)
	}
	now = now.Add(-time.Second)
	if err := service.Logout(context.Background(), auth.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(context.Background(), auth.Token); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("revoked session still authenticated", err)
	}
}

func TestStorageReadFailureIsNotDisguisedAsInvalidPassword(t *testing.T) {
	repo := newTestRepository()
	storageFailure := errors.New("database unavailable")
	repo.readError = storageFailure
	service := New(repo)
	if _, err := service.Login(context.Background(), Login{Email: "alice@example.test", Password: "invalid-password"}); !errors.Is(err, storageFailure) {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(context.Background(), "server-issued-token"); !errors.Is(err, storageFailure) {
		t.Fatal(err)
	}
}

func TestRecoveryCodeExpiryOneTimeRotationAndSessionRevocation(t *testing.T) {
	repo := newTestRepository()
	service := New(repo)
	now := time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return now }
	first, err := service.Register(context.Background(), Registration{Email: "recover@example.test", Name: "Recover", Password: "correct-horse-battery-123"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Login(context.Background(), Login{Email: first.User.Email, Password: "correct-horse-battery-123"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreateRecoveryCode(context.Background(), first.Token, "wrong-current-password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password issued recovery code: %v", err)
	}
	code, err := service.CreateRecoveryCode(context.Background(), first.Token, "correct-horse-battery-123")
	if err != nil {
		t.Fatal(err)
	}
	userID := first.User.ID
	record := repo.state.recovery[userID]
	if record.Digest == code || record.Digest != TokenDigest(code) || len(repo.state.sessions) != 2 {
		t.Fatal("recovery plaintext persisted or sessions changed during issuance")
	}
	if err := service.Recover(context.Background(), Recovery{Email: first.User.Email, Code: code, Password: "new-correct-horse-123"}); err != nil {
		t.Fatal(err)
	}
	if len(repo.state.sessions) != 0 || len(repo.state.recovery) != 0 {
		t.Fatal("successful recovery did not atomically revoke sessions and consume code")
	}
	if _, err := service.Authenticate(context.Background(), first.Token); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("original session survived recovery")
	}
	if _, err := service.Authenticate(context.Background(), second.Token); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("second session survived recovery")
	}
	if _, err := service.Login(context.Background(), Login{Email: first.User.Email, Password: "correct-horse-battery-123"}); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal("old password survived recovery")
	}
	if _, err := service.Login(context.Background(), Login{Email: first.User.Email, Password: "new-correct-horse-123"}); err != nil {
		t.Fatal("new password failed", err)
	}
	if err := service.Recover(context.Background(), Recovery{Email: first.User.Email, Code: code, Password: "another-correct-password"}); !errors.Is(err, ErrInvalidRecovery) {
		t.Fatal("reused recovery code was accepted", err)
	}
	newSession, err := service.Login(context.Background(), Login{Email: first.User.Email, Password: "new-correct-horse-123"})
	if err != nil {
		t.Fatal(err)
	}
	nextCode, err := service.CreateRecoveryCode(context.Background(), newSession.Token, "new-correct-horse-123")
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(RecoveryCodeLifetime)
	if err := service.Recover(context.Background(), Recovery{Email: first.User.Email, Code: nextCode, Password: "another-correct-password"}); !errors.Is(err, ErrInvalidRecovery) {
		t.Fatal("expired recovery code was accepted", err)
	}
	if _, err := service.Login(context.Background(), Login{Email: first.User.Email, Password: "new-correct-horse-123"}); err != nil {
		t.Fatal("expired recovery code changed the password", err)
	}
}
