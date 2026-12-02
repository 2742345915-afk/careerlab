package modelcredential

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"careerlab/server/internal/modules/account"
	mysqlplatform "careerlab/server/internal/platform/mysql"
	driver "github.com/go-sql-driver/mysql"
)

func TestMySQLBYOKEncryptionIsolationVersionsAndAccountDeletion(t *testing.T) {
	dsn := os.Getenv("MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("MYSQL_TEST_DSN absent; actual encrypted MySQL credential storage was not tested")
	}
	cfg, err := driver.ParseDSN(dsn)
	if err != nil || !(strings.HasSuffix(cfg.DBName, "_test") || strings.HasSuffix(cfg.DBName, "_acceptance")) {
		t.Fatal("BYOK integration requires an isolated *_test or *_acceptance schema")
	}
	ctx, stop := context.WithTimeout(context.Background(), 35*time.Second)
	defer stop()
	db, err := mysqlplatform.Open(ctx, dsn, os.Getenv("MYSQL_TEST_MIGRATION_DSN"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	random := func() string { var b [12]byte; rand.Read(b[:]); return "byok_" + hex.EncodeToString(b[:]) }
	owner, other := random(), random()
	for _, uid := range []string{owner, other} {
		payload, _ := json.Marshal(map[string]any{"id": uid, "deleted": false})
		if _, err = db.ExecContext(ctx, `INSERT INTO account_users(id,email,payload) VALUES(?,?,?)`, uid, uid+"@fixture.test", payload); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		for _, uid := range []string{owner, other} {
			db.ExecContext(context.Background(), `DELETE FROM account_model_credentials WHERE owner_id=?`, uid)
			db.ExecContext(context.Background(), `DELETE FROM account_users WHERE id=?`, uid)
		}
	}()
	options := testOptions()
	s := NewService(db, options)
	assertCode := func(err error, code string) {
		t.Helper()
		var e *Error
		if !errors.As(err, &e) || e.Code != code {
			t.Fatalf("expected %s, got %v", code, err)
		}
	}
	initial, err := s.Get(ctx, owner)
	if err != nil || initial.Configured || initial.Version != 0 || len(initial.Providers) != 3 {
		t.Fatal("invalid empty public configuration", err)
	}
	_, err = s.Resolve(ctx, owner, nil)
	assertCode(err, "MODEL_KEY_REQUIRED")
	input := PutInput{Provider: "OPENAI", Model: "gpt-4o-mini", APIKey: "fixture-owner-secret-ABCD"}
	public, err := s.Put(ctx, owner, input)
	if err != nil || !public.Configured || public.Version != 1 || public.KeyHint != "ABCD" {
		t.Fatal("configuration was not saved", err)
	}
	encoded, _ := json.Marshal(public)
	if bytes.Contains(encoded, []byte(input.APIKey)) || bytes.Contains(encoded, []byte("ciphertext")) || bytes.Contains(encoded, []byte("apiKey")) {
		t.Fatal("public configuration leaked credential fields")
	}
	version := public.Version
	var beforeRotationCiphertext, beforeRotationNonce []byte
	if err = db.QueryRowContext(ctx, `SELECT ciphertext,nonce FROM account_model_credentials WHERE owner_id=?`, owner).Scan(&beforeRotationCiphertext, &beforeRotationNonce); err != nil {
		t.Fatal("read pre-rotation ciphertext", err)
	}
	currentOptions := testOptions()
	currentOptions.EncryptionKey = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x6d}, 32))
	currentOptions.PreviousEncryptionKey = options.EncryptionKey
	rotating := NewService(db, currentOptions)
	if rotating.aead == nil || rotating.previous == nil {
		t.Fatal("current and previous encryption keys did not initialize")
	}
	wrongPreviousOptions := currentOptions
	wrongPreviousOptions.PreviousEncryptionKey = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x7c}, 32))
	if _, err = NewService(db, wrongPreviousOptions).Resolve(ctx, owner, nil); err == nil {
		t.Fatal("incorrect previous key decrypted an old credential")
	}
	rotated, err := rotating.Resolve(ctx, owner, &version)
	if err != nil || rotated.APIKey != input.APIKey || rotated.Version != version {
		t.Fatal("previous-key credential was not transparently rotated", err)
	}
	var afterRotationCiphertext, afterRotationNonce []byte
	var rotatedVersion int64
	if err = db.QueryRowContext(ctx, `SELECT ciphertext,nonce,credential_version FROM account_model_credentials WHERE owner_id=?`, owner).Scan(&afterRotationCiphertext, &afterRotationNonce, &rotatedVersion); err != nil {
		t.Fatal("read post-rotation ciphertext", err)
	}
	if bytes.Equal(beforeRotationCiphertext, afterRotationCiphertext) || bytes.Equal(beforeRotationNonce, afterRotationNonce) || rotatedVersion != version {
		t.Fatal("rotation did not replace ciphertext and nonce while preserving credential version")
	}
	if _, err = NewService(db, options).Resolve(ctx, owner, nil); err == nil {
		t.Fatal("old key decrypted a credential after migration")
	}
	currentCredential, err := NewService(db, currentOptions).Resolve(ctx, owner, &version)
	if err != nil || currentCredential.APIKey != input.APIKey {
		t.Fatal("new key could not read rotated credential", err)
	}
	s = rotating
	credential, err := (&Service{DB: db, aead: s.aead, providers: s.providers}).Resolve(ctx, owner, &version)
	if err != nil || credential.APIKey != input.APIKey || credential.BaseURL != "https://api.openai.com/v1" {
		t.Fatalf("restart credential resolution failed: err=%v key_matches=%t key_len=%d expected_len=%d provider=%s base_url=%q", err, credential.APIKey == input.APIKey, len(credential.APIKey), len(input.APIKey), credential.Provider, credential.BaseURL)
	}
	var encrypted, nonce []byte
	if err = db.QueryRowContext(ctx, `SELECT ciphertext,nonce FROM account_model_credentials WHERE owner_id=?`, owner).Scan(&encrypted, &nonce); err != nil || bytes.Contains(encrypted, []byte(input.APIKey)) || len(nonce) != 12 {
		t.Fatal("secret not stored as bounded authenticated ciphertext", err)
	}
	_, err = s.Resolve(ctx, other, nil)
	assertCode(err, "MODEL_KEY_REQUIRED")
	otherInput := PutInput{Provider: "DEEPSEEK", Model: "deepseek-chat", APIKey: "fixture-other-secret-WXYZ"}
	if _, err = s.Put(ctx, other, otherInput); err != nil {
		t.Fatal(err)
	}
	otherCredential, err := s.Resolve(ctx, other, nil)
	if err != nil || otherCredential.APIKey != otherInput.APIKey {
		t.Fatal("cross-account credential isolation failed", err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE account_model_credentials SET provider='OPENAI',ciphertext=?,nonce=? WHERE owner_id=?`, encrypted, nonce, other); err != nil {
		t.Fatal(err)
	}
	_, err = s.Resolve(ctx, other, nil)
	assertCode(err, "MODEL_CREDENTIAL_UNAVAILABLE")
	if _, err = s.Put(ctx, other, otherInput); err != nil {
		t.Fatal(err)
	}
	for _, in := range []PutInput{{Provider: "CUSTOM", Model: "x", APIKey: "secret"}, {Provider: "OPENAI", Model: "", APIKey: "secret"}, {Provider: "OPENAI", Model: "x", APIKey: ""}, {Provider: "OPENAI", Model: "x", APIKey: "secret\nheader"}} {
		if _, err = s.Put(ctx, owner, in); err == nil {
			t.Fatal("invalid credential accepted")
		}
	}
	input.APIKey = "fixture-replacement-secret-EFGH"
	updated, err := s.Put(ctx, owner, input)
	if err != nil || updated.Version != 2 {
		t.Fatal("replacement did not increment version", err)
	}
	_, err = s.Resolve(ctx, owner, &version)
	assertCode(err, "MODEL_CREDENTIAL_CHANGED")
	var newNonce []byte
	if err = db.QueryRowContext(ctx, `SELECT nonce FROM account_model_credentials WHERE owner_id=?`, owner).Scan(&newNonce); err != nil || bytes.Equal(nonce, newNonce) {
		t.Fatal("fresh AES-GCM nonce not used", err)
	}
	h := New(db, func(r *http.Request) (string, error) {
		if r.Header.Get("X-Fixture-Owner") == "" {
			return "", account.ErrUnauthenticated
		}
		return r.Header.Get("X-Fixture-Owner"), nil
		}, currentOptions)
	httpCall := func(method, path, actor, token, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Fixture-Owner", actor)
		r.Header.Set("X-Service-Token", token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("credential response cached")
		}
		return w
	}
	for _, tc := range []struct {
		actor, token string
		status       int
	}{{owner, "", 403}, {"", options.ServiceToken, 401}, {owner, options.ServiceToken, 200}} {
		w := httpCall("GET", "/api/v1/internal/me/model-credential", tc.actor, tc.token, "")
		if w.Code != tc.status {
			t.Fatal("internal credential authorization", w.Code, tc.status)
		}
	}
	if w := httpCall("GET", "/api/v1/internal/me/model-credential?expectedVersion=1", owner, options.ServiceToken, ""); w.Code != 409 {
		t.Fatal("stale HTTP credential version accepted", w.Code)
	}
	if w := httpCall("PUT", "/api/v1/me/model-config", owner, "", `{"provider":"OPENAI","model":"gpt-4o-mini","apiKey":"another-secret","baseURL":"https://evil.test"}`); w.Code != 400 {
		t.Fatal("arbitrary base URL accepted", w.Code)
	}
	w := httpCall("GET", "/api/v1/me/model-config", owner, "", "")
	if w.Code != 200 || strings.Contains(w.Body.String(), input.APIKey) || strings.Contains(w.Body.String(), "ciphertext") {
		t.Fatal("public HTTP credential leak")
	}
	// Deletion rolls back with its caller rather than clearing a separate pool.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = DeleteAccountTx(ctx, tx, owner); err != nil {
		t.Fatal(err)
	}
	tx.Rollback()
	if _, err = s.Resolve(ctx, owner, nil); err != nil {
		t.Fatal("rolled-back credential deletion escaped transaction", err)
	}
	deleted, err := s.Delete(ctx, owner)
	if err != nil || deleted.Configured || deleted.Version != 3 || deleted.KeyHint != "" || deleted.Provider != "" {
		t.Fatal("credential deletion tombstone incorrect", err)
	}
	var cleared bool
	if err = db.QueryRowContext(ctx, `SELECT ciphertext IS NULL AND nonce IS NULL AND key_hint='' FROM account_model_credentials WHERE owner_id=?`, owner).Scan(&cleared); err != nil || !cleared {
		t.Fatal("deleted ciphertext retained", err)
	}
	_, err = s.Resolve(ctx, owner, &version)
	assertCode(err, "MODEL_KEY_REQUIRED")
	readded, err := s.Put(ctx, owner, input)
	if err != nil || readded.Version != 4 {
		t.Fatal("deleted credential version reused", err)
	}
	// Actual account tombstone transaction blocks and then rejects a late PUT.
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var lock int
	if err = tx.QueryRowContext(ctx, `SELECT id FROM platform_core_lock WHERE id=1 FOR UPDATE`).Scan(&lock); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE account_users SET payload=JSON_SET(payload,'$.deleted',true) WHERE id=?`, owner); err != nil {
		t.Fatal(err)
	}
	if err = DeleteAccountTx(ctx, tx, owner); err != nil {
		t.Fatal(err)
	}
	late := make(chan error, 1)
	go func() { _, e := s.Put(ctx, owner, input); late <- e }()
	select {
	case e := <-late:
		t.Fatal("late credential writer bypassed account deletion barrier", e)
	case <-time.After(80 * time.Millisecond):
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = <-late; !errors.Is(err, account.ErrUnauthenticated) {
		t.Fatal("account resurrected credential after deletion", err)
	}
	if err = db.QueryRowContext(ctx, `SELECT ciphertext IS NULL AND nonce IS NULL AND provider='' AND key_hint='' FROM account_model_credentials WHERE owner_id=?`, owner).Scan(&cleared); err != nil || !cleared {
		t.Fatal("account deletion retained credential", err)
	}
	if _, err = s.Resolve(ctx, other, nil); err != nil {
		t.Fatal("account deletion affected another owner's credential", err)
	}
}

func TestMySQLRotateAllPreservesVersionsAndSkipsTombstones(t *testing.T) {
	dsn := os.Getenv("MODEL_CREDENTIAL_ROTATION_TEST_DSN")
	if dsn == "" {
		t.Skip("MODEL_CREDENTIAL_ROTATION_TEST_DSN absent; all-row key rotation was not tested")
	}
	cfg, err := driver.ParseDSN(dsn)
	if err != nil || !strings.HasSuffix(cfg.DBName, "_test") {
		t.Fatal("all-row key rotation requires a dedicated *_test schema")
	}
	ctx, stop := context.WithTimeout(context.Background(), 45*time.Second)
	defer stop()
	migrationDSN := os.Getenv("MODEL_CREDENTIAL_ROTATION_TEST_MIGRATION_DSN")
	if migrationDSN == "" {
		migrationDSN = os.Getenv("MYSQL_TEST_MIGRATION_DSN")
	}
	db, err := mysqlplatform.Open(ctx, dsn, migrationDSN, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var existing int
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM account_model_credentials WHERE ciphertext IS NOT NULL`).Scan(&existing); err != nil {
		t.Fatal(err)
	}
	if existing != 0 {
		t.Skip("all-row key rotation requires an empty dedicated credential test schema")
	}
	random := func() string {
		var b [12]byte
		if _, err := rand.Read(b[:]); err != nil {
			t.Fatal(err)
		}
		return "rotate_" + hex.EncodeToString(b[:])
	}
	owners := []string{random(), random(), random()}
	for _, owner := range owners {
		payload, _ := json.Marshal(map[string]any{"id": owner, "deleted": false})
		if _, err = db.ExecContext(ctx, `INSERT INTO account_users(id,email,payload) VALUES(?,?,?)`, owner, owner+"@fixture.test", payload); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		for _, owner := range owners {
			db.ExecContext(context.Background(), `DELETE FROM account_model_credentials WHERE owner_id=?`, owner)
			db.ExecContext(context.Background(), `DELETE FROM account_users WHERE id=?`, owner)
		}
	}()
	oldOptions := testOptions()
	oldService := NewService(db, oldOptions)
	for _, owner := range owners {
		if _, err = oldService.Put(ctx, owner, PutInput{Provider: "OPENAI", Model: "gpt-4o-mini", APIKey: "fixture-rotation-" + owner}); err != nil {
			t.Fatal(err)
		}
	}
	deleted, err := oldService.Delete(ctx, owners[2])
	if err != nil || deleted.Configured || deleted.Version != 2 {
		t.Fatal("failed to create deletion tombstone", err)
	}
	currentOptions := testOptions()
	currentOptions.EncryptionKey = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x6d}, 32))
	currentOptions.PreviousEncryptionKey = oldOptions.EncryptionKey
	currentService := NewService(db, currentOptions)
	count, err := currentService.RotateAll(ctx)
	if err != nil || count != 2 {
		t.Fatalf("RotateAll migrated %d rows: %v", count, err)
	}
	count, err = currentService.RotateAll(ctx)
	if err != nil || count != 0 {
		t.Fatalf("second RotateAll was not idempotent: count=%d err=%v", count, err)
	}
	for index, owner := range owners {
		var version int64
		var ciphertext, nonce []byte
		if err = db.QueryRowContext(ctx, `SELECT credential_version,ciphertext,nonce FROM account_model_credentials WHERE owner_id=?`, owner).Scan(&version, &ciphertext, &nonce); err != nil {
			t.Fatal(err)
		}
		if index == 2 {
			if version != 2 || ciphertext != nil || nonce != nil {
				t.Fatal("RotateAll altered a deleted credential tombstone")
			}
			continue
		}
		if version != 1 || len(ciphertext) == 0 || len(nonce) != 12 {
			t.Fatal("RotateAll changed a credential version or lost ciphertext")
		}
		if _, err = NewService(db, oldOptions).Resolve(ctx, owner, nil); err == nil {
			t.Fatal("old key decrypted a credential after RotateAll")
		}
		credential, resolveErr := NewService(db, testOptionsWithKey(currentOptions.EncryptionKey)).Resolve(ctx, owner, nil)
		if resolveErr != nil || credential.APIKey != "fixture-rotation-"+owner {
			t.Fatal("new key could not resolve migrated credential", resolveErr)
		}
	}
}
