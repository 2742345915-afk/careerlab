// Package mysql owns configured MySQL connectivity and versioned migrations.
package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"careerlab/server/migrations"
	driver "github.com/go-sql-driver/mysql"
	"github.com/golang-migrate/migrate/v4"
	migratemysql "github.com/golang-migrate/migrate/v4/database/mysql"
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

// Open requires the user-configured server DSN; it never creates a database or writes to a local
// file and never falls back to a JSON file. Secrets are not included in errors.
func Open(ctx context.Context, dsn, migrationDSN string, runMigrations bool) (*sql.DB, error) {
	cfg, err := driver.ParseDSN(dsn)
	if err != nil || cfg.DBName == "" {
		return nil, errors.New("MYSQL_DSN must name an existing configured MySQL database")
	}
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	cfg.Timeout = 5 * time.Second
	cfg.ReadTimeout = 15 * time.Second
	cfg.WriteTimeout = 15 * time.Second
	if cfg.Params == nil {
		cfg.Params = map[string]string{}
	}
	cfg.Collation = "utf8mb4_bin"
	cfg.Params["time_zone"] = "'+00:00'"
	if runMigrations {
		migrationConfig := cfg
		if migrationDSN != "" {
			migrationConfig, err = driver.ParseDSN(migrationDSN)
			if err != nil || migrationConfig.DBName != cfg.DBName || migrationConfig.Net != cfg.Net || migrationConfig.Addr != cfg.Addr {
				return nil, errors.New("MYSQL_MIGRATION_DSN must name the same MySQL server and database")
			}
			migrationConfig.ParseTime = true
			migrationConfig.Loc = time.UTC
			migrationConfig.Timeout = 5 * time.Second
			migrationConfig.ReadTimeout = 30 * time.Second
			migrationConfig.WriteTimeout = 30 * time.Second
			if migrationConfig.Params == nil {
				migrationConfig.Params = map[string]string{}
			}
			migrationConfig.Collation = "utf8mb4_bin"
			migrationConfig.Params["time_zone"] = "'+00:00'"
		}
		if err := migrateUp(ctx, migrationConfig); err != nil {
			return nil, err
		}
	}
	connector, err := driver.NewConnector(cfg)
	if err != nil {
		return nil, errors.New("invalid MySQL connection options")
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(12)
	db.SetMaxIdleConns(4)
	db.SetConnMaxIdleTime(5 * time.Minute)
	db.SetConnMaxLifetime(30 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, errors.New("configured MySQL connection failed")
	}
	var exists int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name='account_users'`).Scan(&exists); err != nil || exists != 1 {
		db.Close()
		return nil, errors.New("MySQL schema unavailable; explicitly enable RUN_MIGRATIONS for first startup")
	}
	return db, nil
}
func migrateUp(ctx context.Context, cfg *driver.Config) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	source, err := iofs.New(migrations.Files, ".")
	if err != nil {
		return err
	}
	copy := cfg.Clone()
	copy.MultiStatements = true
	connector, err := driver.NewConnector(copy)
	if err != nil {
		source.Close()
		return errors.New("invalid migration connection options")
	}
	db := sql.OpenDB(connector)
	defer db.Close()
	db.SetMaxOpenConns(2)
	if err := db.PingContext(ctx); err != nil {
		source.Close()
		return errors.New("configured MySQL connection failed before migrations")
	}
	database, err := migratemysql.WithInstance(db, &migratemysql.Config{DatabaseName: cfg.DBName})
	if err != nil {
		source.Close()
		return fmt.Errorf("initialize MySQL migration driver: %w", err)
	}
	m, err := migrate.NewWithInstance("iofs", source, "mysql", database)
	if err != nil {
		source.Close()
		database.Close()
		return err
	}
	defer m.Close()
	m.LockTimeout = 10 * time.Second
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("apply MySQL migrations: %w", err)
	}
	return ctx.Err()
}
