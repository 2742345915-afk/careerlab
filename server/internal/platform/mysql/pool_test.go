package mysql

import (
	"context"
	"strings"
	"testing"
)

func TestInvalidAndMismatchedDatabaseFailClosed(t *testing.T) {
	for _, dsn := range []string{"", "secret-without-a-database", "user:private-password@tcp(127.0.0.1:3306)/"} {
		db, err := Open(context.Background(), dsn, "", false)
		if db != nil || err == nil {
			t.Fatal("missing database unexpectedly accepted")
		}
		if strings.Contains(err.Error(), "private-password") {
			t.Fatal("DSN credentials leaked")
		}
	}
	db, err := Open(context.Background(), "user:private-password@tcp(127.0.0.1:3306)/careerlab", "migrator:private-password@tcp(127.0.0.1:3306)/other", true)
	if db != nil || err == nil || strings.Contains(err.Error(), "private-password") {
		t.Fatalf("mismatched migration database not safely rejected: %v", err)
	}
}
