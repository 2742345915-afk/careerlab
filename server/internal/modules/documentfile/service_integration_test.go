package documentfile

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

func TestMySQLPrivateFileOwnershipImmutabilityDeletionAndLateWrites(t *testing.T) {
	dsn := os.Getenv("MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("MYSQL_TEST_DSN absent; actual MySQL file persistence was not tested")
	}
	cfg, err := driver.ParseDSN(dsn)
	if err != nil || !(strings.HasSuffix(cfg.DBName, "_test") || strings.HasSuffix(cfg.DBName, "_acceptance")) {
		t.Fatal("file integration requires a dedicated *_test or *_acceptance schema")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	db, err := mysqlplatform.Open(ctx, dsn, os.Getenv("MYSQL_TEST_MIGRATION_DSN"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	random := func(prefix string) string {
		var b [12]byte
		rand.Read(b[:])
		return prefix + "_" + hex.EncodeToString(b[:])
	}
	owner, other := random("file_owner"), random("file_other")
	sources := []string{random("resume"), random("resume"), random("resume"), random("resume"), random("resume")}
	for _, uid := range []string{owner, other} {
		p, _ := json.Marshal(map[string]any{"id": uid, "email": uid + "@fixture.test", "deleted": false})
		if _, err = db.ExecContext(ctx, `INSERT INTO account_users(id,email,payload) VALUES(?,?,?)`, uid, uid+"@fixture.test", p); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		clean, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		for _, uid := range []string{owner, other} {
			for _, q := range []string{`DELETE FROM document_files WHERE owner_id=?`, `DELETE FROM document_file_owners WHERE owner_id=?`, `DELETE FROM resume_versions WHERE owner_id=?`, `DELETE FROM account_users WHERE id=?`} {
				if _, e := db.ExecContext(clean, q, uid); e != nil {
					t.Error(e)
				}
			}
		}
	}()
	for n, source := range sources {
		uid := owner
		if n == 2 {
			uid = other
		}
		p, _ := json.Marshal(map[string]any{"id": source, "ownerId": uid, "text": "用户修正后的文本与原文件分别保留", "hash": hash([]byte("corrected text"))})
		if _, err = db.ExecContext(ctx, `INSERT INTO resume_versions(id,owner_id,document_id,version,payload) VALUES(?,?,?,1,?)`, source, uid, source, p); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{DB: db}
	input := UploadInput{RequestID: "immutable-file-request", Filename: "本人原始资料.txt", Base64: base64.StdEncoding.EncodeToString([]byte("原文件独立内容\nline2"))}
	m, replayed, err := s.Put(ctx, owner, sources[0], input)
	if err != nil || replayed || m.Bytes == 0 || m.Status != "STORED" {
		t.Fatal(err, replayed, m)
	}
	if _, replayed, err = s.Put(ctx, owner, sources[0], input); err != nil || !replayed {
		t.Fatal("exact upload did not replay", err)
	}
	changed := input
	changed.Base64 = base64.StdEncoding.EncodeToString([]byte("changed original"))
	if _, _, err = s.Put(ctx, owner, sources[0], changed); err == nil {
		t.Fatal("immutable original overwritten")
	}
	if _, _, err = s.Put(ctx, owner, sources[1], input); err == nil {
		t.Fatal("request id reused on another source")
	}
	if _, err = s.Get(ctx, other, sources[0]); err == nil {
		t.Fatal("another account read private metadata")
	}
	if err = s.Delete(ctx, other, sources[0]); err == nil {
		t.Fatal("another account deleted private original")
	}
	if _, _, err = s.Open(ctx, other, sources[0]); err == nil {
		t.Fatal("another account downloaded private original")
	}
	// A new service instance reads the same MySQL bytes; no local-file adapter.
	m2, body, err := (&Service{DB: db}).Open(ctx, owner, sources[0])
	if err != nil || hash(body) != m.SHA256 || m2.ResumeTextHash != hash([]byte("corrected text")) {
		t.Fatal("persistent original/text linkage mismatch", err)
	}
	h := New(db, func(r *http.Request) (string, error) {
		if r.Header.Get("X-Fixture-Owner") == "" {
			return "", account.ErrUnauthenticated
		}
		return r.Header.Get("X-Fixture-Owner"), nil
	})
	for _, tc := range []struct {
		owner string
		code  int
	}{{owner, 200}, {other, 404}, {"", 401}} {
		r := httptest.NewRequest("GET", "/api/v1/resumes/"+sources[0]+"/file/content", nil)
		r.Header.Set("X-Fixture-Owner", tc.owner)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Fatal("controlled download status", w.Code, tc.code)
		}
		if tc.code == 200 && (w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment;") || w.Body.String() != string(body)) {
			t.Fatal("unsafe download headers or changed bytes")
		}
	}
	// Source erase must be on the caller's transaction and must roll back.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = DeleteSourceTx(ctx, tx, owner, sources[0]); err != nil {
		t.Fatal(err)
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Get(ctx, owner, sources[0]); err != nil {
		t.Fatal("rolled-back source erase leaked", err)
	}
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var lock int
	if err = tx.QueryRowContext(ctx, `SELECT id FROM platform_core_lock WHERE id=1 FOR UPDATE`).Scan(&lock); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE resume_versions SET deleted=TRUE,payload=JSON_SET(payload,'$.deleted',true) WHERE id=?`, sources[0]); err != nil {
		t.Fatal(err)
	}
	if err = DeleteSourceTx(ctx, tx, owner, sources[0]); err != nil {
		t.Fatal(err)
	}
	late := make(chan error, 1)
	go func() { _, _, e := s.Put(ctx, owner, sources[0], input); late <- e }()
	select {
	case e := <-late:
		t.Fatal("late source writer did not wait for tombstone", e)
	case <-time.After(80 * time.Millisecond):
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = <-late; err == nil {
		t.Fatal("source resurrected by late upload")
	}
	assertErased := func(source string) {
		t.Helper()
		var absent bool
		var size int
		var name, sha string
		if e := db.QueryRowContext(ctx, `SELECT content IS NULL,byte_size,filename,sha256 FROM document_files WHERE resume_version_id=?`, source).Scan(&absent, &size, &name, &sha); e != nil || !absent || size != 0 || name != "" || sha != "" {
			t.Fatal("raw file or identifying metadata retained", e)
		}
	}
	assertErased(sources[0])
	if _, err = s.Get(ctx, owner, sources[0]); err == nil {
		t.Fatal("deleted source metadata remained readable")
	}
	// Removing just the original keeps the independently corrected text.
	input.RequestID = "delete-original-only"
	if _, _, err = s.Put(ctx, owner, sources[1], input); err != nil {
		t.Fatal(err)
	}
	if err = s.Delete(ctx, owner, sources[1]); err != nil {
		t.Fatal(err)
	}
	assertErased(sources[1])
	if err = s.Delete(ctx, owner, sources[1]); err != nil {
		t.Fatal("delete receipt was not idempotent", err)
	}
	if _, _, err = s.Put(ctx, owner, sources[1], input); err == nil {
		t.Fatal("erased immutable version resurrected")
	}
	var sourceDeleted bool
	if err = db.QueryRowContext(ctx, `SELECT deleted FROM resume_versions WHERE id=?`, sources[1]).Scan(&sourceDeleted); err != nil || sourceDeleted {
		t.Fatal("file-only deletion deleted corrected source", err)
	}
	input.RequestID = "other-private-original"
	if _, _, err = s.Put(ctx, other, sources[2], input); err != nil {
		t.Fatal(err)
	}
	input.RequestID = "account-private-original"
	post := func(in any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(in)
		r := httptest.NewRequest("POST", "/api/v1/resumes/"+sources[3]+"/file", bytes.NewReader(b))
		r.Header.Set("X-Fixture-Owner", owner)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := post(input); w.Code != 201 {
		t.Fatal("HTTP upload did not create original", w.Code, w.Body.String())
	}
	if w := post(input); w.Code != 200 {
		t.Fatal("HTTP upload did not replay original", w.Code, w.Body.String())
	}
	if w := post(map[string]any{"requestId": input.RequestID, "filename": input.Filename, "base64": input.Base64, "ownerId": other}); w.Code != 400 {
		t.Fatal("HTTP upload accepted self-reported owner", w.Code)
	}
	r := httptest.NewRequest("GET", "/api/v1/resumes/"+sources[3]+"/file", nil)
	r.Header.Set("X-Fixture-Owner", owner)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var actual Metadata
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &actual) != nil || actual.Filename != input.Filename || actual.ResumeVersionID != sources[3] || actual.SHA256 != hash(body) {
		t.Fatal("HTTP file metadata incorrect", w.Code)
	}
	// Exercise the promised exact 10MiB limit through the real MySQL packet/BLOB
	// path, not just a validation-only boundary or a smaller synthetic file.
	large := UploadInput{RequestID: "maximum-size-original", Filename: "maximum.txt", Base64: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("x"), MaxFileBytes))}
	largeMeta, _, err := s.Put(ctx, owner, sources[4], large)
	if err != nil || largeMeta.Bytes != MaxFileBytes {
		t.Fatal("10MiB original did not persist", err)
	}
	_, largeBody, err := s.Open(ctx, owner, sources[4])
	if err != nil || len(largeBody) != MaxFileBytes {
		t.Fatal("10MiB original did not download intact", err)
	}
	// Account erase rollback and late writes share the credential tombstone lock.
	for _, commit := range []bool{false, true} {
		tx, err = db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err = tx.QueryRowContext(ctx, `SELECT id FROM platform_core_lock WHERE id=1 FOR UPDATE`).Scan(&lock); err != nil {
			t.Fatal(err)
		}
		if _, err = tx.ExecContext(ctx, `UPDATE account_users SET payload=JSON_SET(payload,'$.deleted',true) WHERE id=?`, owner); err != nil {
			t.Fatal(err)
		}
		if err = DeleteAccountTx(ctx, tx, owner); err != nil {
			t.Fatal(err)
		}
		if !commit {
			tx.Rollback()
			if _, err = s.Get(ctx, owner, sources[3]); err != nil {
				t.Fatal("account rollback erased file", err)
			}
			continue
		}
		go func() { _, _, e := s.Put(ctx, owner, sources[3], input); late <- e }()
		select {
		case e := <-late:
			t.Fatal("late account writer bypassed lock", e)
		case <-time.After(80 * time.Millisecond):
		}
		if err = tx.Commit(); err != nil {
			t.Fatal(err)
		}
		if err = <-late; !errors.Is(err, account.ErrUnauthenticated) {
			t.Fatal("account tombstone did not reject late upload", err)
		}
	}
	assertErased(sources[3])
	assertErased(sources[4])
	if _, err = s.Get(ctx, other, sources[2]); err != nil {
		t.Fatal("account erasure changed another owner's original", err)
	}
	// Confirm no BLOB can be returned by an ordinary caller after account erase.
	if _, _, err = s.Open(ctx, owner, sources[3]); !errors.Is(err, account.ErrUnauthenticated) {
		t.Fatal("deleted account downloaded original", err)
	}
}
