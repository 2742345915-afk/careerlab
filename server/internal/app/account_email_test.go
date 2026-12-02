package app

import (
	"context"
	"strings"
	"testing"
)

type fakeMailer struct {
	recipient, subject, body string
	calls                    int
}

func (m *fakeMailer) Send(_ context.Context, recipient, subject, body string) error {
	m.recipient, m.subject, m.body, m.calls = recipient, subject, body, m.calls+1
	return nil
}

func TestEmailVerificationAndPasswordResetUseOneTimeTokens(t *testing.T) {
	mailer := &fakeMailer{}
	s, _ := New(Config{DataPath: t.TempDir() + "/state.json", ServiceToken: "test-service-token", EmailMailer: mailer, EmailPublicURL: "http://localhost:3001"})
	defer s.Close()
	response := call(t, s, "POST", "/api/v1/auth/register", map[string]any{"email": "verified@example.test", "password": "correct-horse-battery-123", "name": "Verified"}, nil, false)
	mustStatus(t, response, 202)
	verificationMail := mailer.body
	duplicate := call(t, s, "POST", "/api/v1/auth/register", map[string]any{"email": "verified@example.test", "password": "different-password-123", "name": "Different"}, nil, false)
	mustStatus(t, duplicate, 202)
	if response.Body.String() != duplicate.Body.String() {
		t.Fatal("registration response disclosed whether the email was already registered")
	}
	if got := call(t, s, "POST", "/api/v1/auth/login", map[string]any{"email": "verified@example.test", "password": "correct-horse-battery-123"}, nil, false); got.Code != 403 {
		t.Fatalf("unverified account login status: %d", got.Code)
	}
	if mailer.calls != 2 || !strings.Contains(verificationMail, "/verify-email?token=") {
		t.Fatalf("verification mail not sent: %+v", mailer)
	}
	query := strings.SplitN(strings.Split(verificationMail, "/verify-email?token=")[1], "\n", 2)[0]
	verify := call(t, s, "POST", "/api/v1/auth/email-verification/confirm", map[string]any{"token": query}, nil, false)
	mustStatus(t, verify, 200)
	if got := call(t, s, "POST", "/api/v1/auth/email-verification/confirm", map[string]any{"token": query}, nil, false); got.Code != 400 {
		t.Fatalf("verification token was reusable: %d", got.Code)
	}
	login := call(t, s, "POST", "/api/v1/auth/login", map[string]any{"email": "verified@example.test", "password": "correct-horse-battery-123"}, nil, false)
	mustStatus(t, login, 200)
	reset := call(t, s, "POST", "/api/v1/auth/password-reset/request", map[string]any{"email": "verified@example.test"}, nil, false)
	mustStatus(t, reset, 200)
	resetResponse := reset.Body.String()
	resetMail := mailer.body
	if !strings.Contains(resetMail, "/reset-password?token=") {
		t.Fatalf("reset mail not sent: %+v", mailer)
	}
	resetToken := strings.SplitN(strings.Split(resetMail, "/reset-password?token=")[1], "\n", 2)[0]
	if strings.Contains(resetResponse, resetToken) {
		t.Fatal("reset token leaked in HTTP response")
	}
	unknownReset := call(t, s, "POST", "/api/v1/auth/password-reset/request", map[string]any{"email": "unknown@example.test"}, nil, false)
	mustStatus(t, unknownReset, 200)
	if unknownReset.Body.String() != resetResponse || strings.Contains(mailer.body, "?token=") {
		t.Fatal("unknown email response differed or received a token-bearing message")
	}
	if mailer.calls != 4 {
		t.Fatalf("expected generic email delivery for registration, duplicate registration and both reset requests; got %d", mailer.calls)
	}
	confirm := call(t, s, "POST", "/api/v1/auth/password-reset/confirm", map[string]any{"token": resetToken, "password": "new-correct-horse-123"}, nil, false)
	mustStatus(t, confirm, 200)
	if got := call(t, s, "POST", "/api/v1/auth/password-reset/confirm", map[string]any{"token": resetToken, "password": "another-correct-horse-123"}, nil, false); got.Code != 400 {
		t.Fatalf("reset token was reusable: %d", got.Code)
	}
	old := call(t, s, "POST", "/api/v1/auth/login", map[string]any{"email": "verified@example.test", "password": "correct-horse-battery-123"}, nil, false)
	mustStatus(t, old, 401)
	newLogin := call(t, s, "POST", "/api/v1/auth/login", map[string]any{"email": "verified@example.test", "password": "new-correct-horse-123"}, nil, false)
	mustStatus(t, newLogin, 200)
}
