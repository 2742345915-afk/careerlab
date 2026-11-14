package app

import (
	"context"
	"encoding/base64"
	"os"
	"strings"
	"testing"
	"time"

	"careerlab/server/internal/modules/documentfile"
	driver "github.com/go-sql-driver/mysql"
)

func TestMySQLActualSourceAndAccountDeletionEraseOriginalFiles(t *testing.T) {
	if dsn := os.Getenv("MYSQL_TEST_DSN"); dsn != "" {
		cfg, err := driver.ParseDSN(dsn)
		if err != nil || !(strings.HasSuffix(cfg.DBName, "_test") || strings.HasSuffix(cfg.DBName, "_acceptance")) {
			t.Fatal("file cascade integration requires a dedicated *_test or *_acceptance schema")
		}
	}
	a, _ := mysqlTestServers(t)
	ctx, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	email := id("file_actual_owner") + "@integration.test"
	c := account(t, a, email)
	otherCookie := account(t, a, id("file_actual_other")+"@integration.test")
	var owner string
	if err := a.Pool().QueryRowContext(ctx, `SELECT id FROM account_users WHERE email=?`, email).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	store := &documentfile.Service{DB: a.Pool()}
	sources := []string{}
	for n := 0; n < 2; n++ {
		w := call(t, a, "POST", "/api/v1/resumes", map[string]any{"name": "原文件集成", "text": "已由用户修正的独立文本"}, c, false)
		mustStatus(t, w, 200)
		v := value[Resume](t, w)
		sources = append(sources, v.ID)
		in := documentfile.UploadInput{RequestID: v.ID, Filename: "original.txt", Base64: base64.StdEncoding.EncodeToString([]byte("原始文件不能保留在删除后"))}
		if _, _, err := store.Put(ctx, owner, v.ID, in); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM document_files WHERE owner_id=?`, `DELETE FROM document_file_owners WHERE owner_id=?`} {
			if _, err := a.Pool().ExecContext(context.Background(), q, owner); err != nil {
				t.Error(err)
			}
		}
	})
	mustStatus(t, call(t, a, "DELETE", "/api/v1/resumes/"+sources[0], nil, c, false), 200)
	if _, err := store.Get(ctx, owner, sources[0]); err == nil {
		t.Fatal("source DELETE did not revoke original")
	}
	var cleared bool
	if err := a.Pool().QueryRowContext(ctx, `SELECT content IS NULL AND filename='' AND sha256='' FROM document_files WHERE resume_version_id=?`, sources[0]).Scan(&cleared); err != nil || !cleared {
		t.Fatal("source DELETE did not clear MySQL original", err)
	}
	if _, err := store.Get(ctx, owner, sources[1]); err != nil {
		t.Fatal("source deletion affected another version", err)
	}
	mustStatus(t, call(t, a, "DELETE", "/api/v1/account", map[string]any{"password": "correct-horse-battery-123", "confirmation": "DELETE"}, c, false), 200)
	if err := a.Pool().QueryRowContext(ctx, `SELECT content IS NULL AND filename='' AND sha256='' FROM document_files WHERE resume_version_id=?`, sources[1]).Scan(&cleared); err != nil || !cleared {
		t.Fatal("account DELETE did not clear MySQL original", err)
	}
	mustStatus(t, call(t, a, "GET", "/api/v1/me", nil, otherCookie, false), 200)
}
