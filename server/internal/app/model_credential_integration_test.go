package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"testing"

	"careerlab/server/internal/modules/modelcredential"
)

func TestMySQLAccountDeletionErasesBYOKCredentialOnExactTransaction(t *testing.T) {
	a, _ := mysqlTestServers(t)
	email := id("byok_actual_owner") + "@integration.test"
	cookie := account(t, a, email)
	ctx := context.Background()
	var owner string
	if err := a.Pool().QueryRowContext(ctx, `SELECT id FROM account_users WHERE email=?`, email).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	s := modelcredential.NewService(a.Pool(), modelcredential.Options{EncryptionKey: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x31}, 32))})
	if _, err := s.Put(ctx, owner, modelcredential.PutInput{Provider: "OPENAI", Model: "gpt-4o-mini", APIKey: "fixture-account-deletion-private-key"}); err != nil {
		t.Fatal(err)
	}
	mustStatus(t, call(t, a, "DELETE", "/api/v1/account", map[string]any{"password": "correct-horse-battery-123", "confirmation": "DELETE"}, cookie, false), 200)
	var cleared bool
	var version int64
	if err := a.Pool().QueryRowContext(ctx, `SELECT ciphertext IS NULL AND nonce IS NULL AND provider='' AND model='' AND key_hint='',credential_version FROM account_model_credentials WHERE owner_id=?`, owner).Scan(&cleared, &version); err != nil || !cleared || version != 2 {
		t.Fatal("actual account deletion did not clear encrypted BYOK credential", err)
	}
	if _, err := s.Resolve(ctx, owner, nil); err == nil {
		t.Fatal("deleted account read model credential")
	}
	mustStatus(t, call(t, a, "GET", "/api/v1/me", nil, cookie, false), 401)
}
