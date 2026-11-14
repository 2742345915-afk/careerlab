package practice

import (
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerRequiresConfiguredDatabaseAndAuthenticatedActor(t *testing.T) {
	authCalls := 0
	auth := func(*http.Request) (string, error) { authCalls++; return "", errors.New("not logged in") }
	request := httptest.NewRequest("POST", "/api/v1/practices", strings.NewReader(`{"organizerId":"forged-user"}`))
	w := httptest.NewRecorder()
	New(nil, auth).ServeHTTP(w, request)
	if w.Code != 503 || authCalls != 0 {
		t.Fatalf("unconfigured database should reject without fallback: %d", w.Code)
	}
	w = httptest.NewRecorder()
	New(new(sql.DB), auth).ServeHTTP(w, request)
	if w.Code != 401 || authCalls != 1 {
		t.Fatalf("request-provided identity bypassed authentication: %d", w.Code)
	}
}
