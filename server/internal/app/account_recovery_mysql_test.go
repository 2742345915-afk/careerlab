package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"
)

func TestMySQLAccountRecoveryConsumesCodeAtomically(t *testing.T) {
	a, b := mysqlTestServers(t)
	email := fmt.Sprintf("recovery-%d@integration.test", time.Now().UnixNano())
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = a.Pool().ExecContext(cleanupCtx, `DELETE FROM account_recovery_codes WHERE user_id=(SELECT id FROM account_users WHERE email=?)`, email)
		_, _ = a.Pool().ExecContext(cleanupCtx, `DELETE FROM account_sessions WHERE user_id=(SELECT id FROM account_users WHERE email=?)`, email)
		_, _ = a.Pool().ExecContext(cleanupCtx, `DELETE FROM account_users WHERE email=?`, email)
	})
	first := account(t, a, email)
	login := call(t, b, "POST", "/api/v1/auth/login", map[string]any{"email": email, "password": "correct-horse-battery-123"}, nil, false)
	mustStatus(t, login, 200)
	var second *http.Cookie
	for _, c := range login.Result().Cookies() {
		if c.Name == "careerlab_session" {
			second = c
		}
	}
	if second == nil {
		t.Fatal("second login did not issue a session")
	}
	issued := call(t, a, "POST", "/api/v1/account/recovery-code", map[string]any{"password": "correct-horse-battery-123"}, first, false)
	mustStatus(t, issued, 200)
	var codeResponse struct {
		RecoveryCode string `json:"recoveryCode"`
	}
	if err := json.Unmarshal(issued.Body.Bytes(), &codeResponse); err != nil || len(codeResponse.RecoveryCode) < 32 {
		t.Fatalf("invalid recovery response: %s", issued.Body.String())
	}
	ctx := context.Background()
	var owner, digest string
	var createdAt time.Time
	if err := a.Pool().QueryRowContext(ctx, `SELECT id FROM account_users WHERE email=?`, email).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if err := a.Pool().QueryRowContext(ctx, `SELECT digest,created_at FROM account_recovery_codes WHERE user_id=?`, owner).Scan(&digest, &createdAt); err != nil {
		t.Fatal(err)
	}
	wantDigest := sha256.Sum256([]byte(codeResponse.RecoveryCode))
	if digest != hex.EncodeToString(wantDigest[:]) || digest == codeResponse.RecoveryCode || time.Since(createdAt) > time.Minute {
		t.Fatal("MySQL did not store only the current recovery code digest")
	}
	type result struct {
		status int
		body   string
	}
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for _, server := range []*Server{a, b} {
		wg.Add(1)
		go func(server *Server) {
			defer wg.Done()
			w := call(t, server, "POST", "/api/v1/auth/recover", map[string]any{"email": email, "code": codeResponse.RecoveryCode, "password": "new-correct-horse-123"}, nil, false)
			results <- result{status: w.Code, body: w.Body.String()}
		}(server)
	}
	wg.Wait()
	close(results)
	success, rejected := 0, 0
	for result := range results {
		if result.status == 200 {
			success++
		} else if result.status == 400 {
			rejected++
		} else {
			t.Fatalf("unexpected concurrent recovery response: %+v", result)
		}
	}
	if success != 1 || rejected != 1 {
		t.Fatalf("recovery code was not single-use: success=%d rejected=%d", success, rejected)
	}
	var remaining int
	if err := a.Pool().QueryRowContext(ctx, `SELECT count(*) FROM account_recovery_codes WHERE user_id=?`, owner).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("recovery code was not consumed: remaining=%d err=%v", remaining, err)
	}
	mustStatus(t, call(t, a, "GET", "/api/v1/me", nil, first, false), 401)
	mustStatus(t, call(t, b, "GET", "/api/v1/me", nil, second, false), 401)
	mustStatus(t, call(t, a, "POST", "/api/v1/auth/login", map[string]any{"email": email, "password": "new-correct-horse-123"}, nil, false), 200)
}
