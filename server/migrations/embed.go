// Package migrations embeds versioned database migrations in the API binary.
package migrations

import "embed"

// Files includes down migrations for explicit development rollback tooling;
// application startup only calls Up and never automatically rolls data back.
//
//go:embed *.sql
var Files embed.FS
