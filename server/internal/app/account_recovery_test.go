package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestAccountRecoveryHTTPIssuesDigestOnlyCodeAndRevokesSessions(t *testing.T) {
	s, path := testServer(t)
	first := account(t, s, "recovery-http@example.test")
	secondResponse := call(t, s, "POST", "/api/v1/auth/login", map[string]any{"email": "recovery-http@example.test", "password": "correct-horse-battery-123"}, nil, false)
	mustStatus(t, secondResponse, 200)
	var second *http.Cookie
	for _, c := range secondResponse.Result().Cookies() {
		if c.Name == "careerlab_session" {
			second = c
		}
	}
	if second == nil {
		t.Fatal("second login did not issue a session")
	}
	mustStatus(t, call(t, s, "POST", "/api/v1/account/recovery-code", map[string]any{"password": "wrong-current-password"}, first, false), 401)
	issued := call(t, s, "POST", "/api/v1/account/recovery-code", map[string]any{"password": "correct-horse-battery-123"}, first, false)
	mustStatus(t, issued, 200)
	var body struct {
		RecoveryCode string `json:"recoveryCode"`
	}
	if err := json.Unmarshal(issued.Body.Bytes(), &body); err != nil || len(body.RecoveryCode) < 32 {
		t.Fatalf("invalid recovery response: %s", issued.Body.String())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), body.RecoveryCode) {
		t.Fatal("recovery plaintext was persisted")
	}
	unknown := call(t, s, "POST", "/api/v1/auth/recover", map[string]any{"email": "missing@example.test", "code": body.RecoveryCode, "password": "new-correct-horse-123"}, nil, false)
	mustStatus(t, unknown, 400)
	invalid := call(t, s, "POST", "/api/v1/auth/recover", map[string]any{"email": "recovery-http@example.test", "code": strings.Repeat("x", len(body.RecoveryCode)), "password": "new-correct-horse-123"}, nil, false)
	mustStatus(t, invalid, 400)
	if !bytes.Equal(unknown.Body.Bytes(), invalid.Body.Bytes()) {
		t.Fatalf("recovery response disclosed account existence: unknown=%s invalid=%s", unknown.Body.String(), invalid.Body.String())
	}
	recovered := call(t, s, "POST", "/api/v1/auth/recover", map[string]any{"email": "recovery-http@example.test", "code": body.RecoveryCode, "password": "new-correct-horse-123"}, nil, false)
	mustStatus(t, recovered, 200)
	mustStatus(t, call(t, s, "GET", "/api/v1/me", nil, first, false), 401)
	mustStatus(t, call(t, s, "GET", "/api/v1/me", nil, second, false), 401)
	mustStatus(t, call(t, s, "POST", "/api/v1/auth/recover", map[string]any{"email": "recovery-http@example.test", "code": body.RecoveryCode, "password": "another-correct-password"}, nil, false), 400)
	mustStatus(t, call(t, s, "POST", "/api/v1/auth/login", map[string]any{"email": "recovery-http@example.test", "password": "correct-horse-battery-123"}, nil, false), 401)
	mustStatus(t, call(t, s, "POST", "/api/v1/auth/login", map[string]any{"email": "recovery-http@example.test", "password": "new-correct-horse-123"}, nil, false), 200)
}
