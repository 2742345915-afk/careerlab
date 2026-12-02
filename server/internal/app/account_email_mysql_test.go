package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMySQLEmailTokensAreHashedSingleUseAndRevokeSessions(t *testing.T) {
	a, b := mysqlTestServers(t)
	email := fmt.Sprintf("email-%d@integration.test", time.Now().UnixNano())
	mailer := &fakeMailer{}
	a.cfg.EmailMailer = mailer
	a.cfg.EmailPublicURL = "http://localhost:3001"
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = a.Pool().ExecContext(ctx, `DELETE FROM account_email_tokens WHERE user_id=(SELECT id FROM account_users WHERE email=?)`, email)
		_, _ = a.Pool().ExecContext(ctx, `DELETE FROM account_recovery_codes WHERE user_id=(SELECT id FROM account_users WHERE email=?)`, email)
		_, _ = a.Pool().ExecContext(ctx, `DELETE FROM account_sessions WHERE user_id=(SELECT id FROM account_users WHERE email=?)`, email)
		_, _ = a.Pool().ExecContext(ctx, `DELETE FROM account_users WHERE email=?`, email)
	})

	registered := call(t, a, "POST", "/api/v1/auth/register", map[string]any{"email": email, "password": "correct-horse-battery-123", "name": "Verified"}, nil, false)
	mustStatus(t, registered, http.StatusAccepted)
	verificationToken := mysqlEmailToken(t, mailer.body, "/verify-email")
	if strings.Contains(registered.Body.String(), verificationToken) {
		t.Fatal("verification token leaked in the registration response")
	}
	var owner, digest string
	if err := a.Pool().QueryRow(`SELECT id FROM account_users WHERE email=?`, email).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if err := a.Pool().QueryRow(`SELECT digest FROM account_email_tokens WHERE user_id=? AND kind='VERIFY_EMAIL'`, owner).Scan(&digest); err != nil {
		t.Fatal(err)
	}
	verificationDigest := sha256.Sum256([]byte(verificationToken))
	if digest != hex.EncodeToString(verificationDigest[:]) || digest == verificationToken {
		t.Fatal("MySQL did not store only the verification token digest")
	}
	mustStatus(t, call(t, b, "POST", "/api/v1/auth/email-verification/confirm", map[string]any{"token": verificationToken}, nil, false), http.StatusOK)
	if got := call(t, a, "POST", "/api/v1/auth/email-verification/confirm", map[string]any{"token": verificationToken}, nil, false); got.Code != http.StatusBadRequest {
		t.Fatalf("verification token was reusable: %d", got.Code)
	}

	firstLogin := call(t, a, "POST", "/api/v1/auth/login", map[string]any{"email": email, "password": "correct-horse-battery-123"}, nil, false)
	secondLogin := call(t, b, "POST", "/api/v1/auth/login", map[string]any{"email": email, "password": "correct-horse-battery-123"}, nil, false)
	mustStatus(t, firstLogin, http.StatusOK)
	mustStatus(t, secondLogin, http.StatusOK)
	firstSession := mysqlSessionCookie(t, firstLogin)
	secondSession := mysqlSessionCookie(t, secondLogin)

	resetRequest := call(t, a, "POST", "/api/v1/auth/password-reset/request", map[string]any{"email": email}, nil, false)
	mustStatus(t, resetRequest, http.StatusOK)
	resetToken := mysqlEmailToken(t, mailer.body, "/reset-password")
	if strings.Contains(resetRequest.Body.String(), resetToken) {
		t.Fatal("password reset token leaked in the request response")
	}
	if err := a.Pool().QueryRow(`SELECT digest FROM account_email_tokens WHERE user_id=? AND kind='PASSWORD_RESET'`, owner).Scan(&digest); err != nil {
		t.Fatal(err)
	}
	resetDigest := sha256.Sum256([]byte(resetToken))
	if digest != hex.EncodeToString(resetDigest[:]) || digest == resetToken {
		t.Fatal("MySQL did not store only the password reset token digest")
	}

	type result struct{ status int }
	results := make(chan result, 2)
	var group sync.WaitGroup
	for _, server := range []*Server{a, b} {
		group.Add(1)
		go func(server *Server) {
			defer group.Done()
			response := call(t, server, "POST", "/api/v1/auth/password-reset/confirm", map[string]any{"token": resetToken, "password": "new-correct-horse-123"}, nil, false)
			results <- result{status: response.Code}
		}(server)
	}
	group.Wait()
	close(results)
	success, rejected := 0, 0
	for response := range results {
		switch response.status {
		case http.StatusOK:
			success++
		case http.StatusBadRequest:
			rejected++
		default:
			t.Fatalf("unexpected concurrent reset status: %d", response.status)
		}
	}
	if success != 1 || rejected != 1 {
		t.Fatalf("reset token was not consumed atomically: success=%d rejected=%d", success, rejected)
	}
	var remainingTokens, remainingSessions int
	if err := a.Pool().QueryRow(`SELECT COUNT(*) FROM account_email_tokens WHERE user_id=? AND kind='PASSWORD_RESET'`, owner).Scan(&remainingTokens); err != nil {
		t.Fatal(err)
	}
	if err := a.Pool().QueryRow(`SELECT COUNT(*) FROM account_sessions WHERE user_id=?`, owner).Scan(&remainingSessions); err != nil {
		t.Fatal(err)
	}
	if remainingTokens != 0 || remainingSessions != 0 {
		t.Fatalf("reset did not consume token and revoke sessions: tokens=%d sessions=%d", remainingTokens, remainingSessions)
	}
	mustStatus(t, call(t, a, "GET", "/api/v1/me", nil, firstSession, false), http.StatusUnauthorized)
	mustStatus(t, call(t, b, "GET", "/api/v1/me", nil, secondSession, false), http.StatusUnauthorized)
	mustStatus(t, call(t, a, "POST", "/api/v1/auth/login", map[string]any{"email": email, "password": "new-correct-horse-123"}, nil, false), http.StatusOK)
}

func mysqlEmailToken(t *testing.T, body, route string) string {
	t.Helper()
	marker := route + "?token="
	parts := strings.SplitN(body, marker, 2)
	if len(parts) != 2 {
		t.Fatalf("mailer did not receive a %s link", route)
	}
	return strings.SplitN(parts[1], "\n", 2)[0]
}

func mysqlSessionCookie(t *testing.T, response interface{ Result() *http.Response }) *http.Cookie {
	t.Helper()
	for _, cookie := range response.Result().Cookies() {
		if cookie.Name == "careerlab_session" {
			return cookie
		}
	}
	t.Fatal("login did not issue a session cookie")
	return nil
}
