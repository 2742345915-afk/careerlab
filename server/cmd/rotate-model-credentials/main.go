package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"careerlab/server/internal/modules/modelcredential"
	mysqlplatform "careerlab/server/internal/platform/mysql"
)

func run(ctx context.Context) error {
	dsn := os.Getenv("MYSQL_DSN")
	currentKey := os.Getenv("MODEL_CREDENTIAL_ENCRYPTION_KEY")
	previousKey := os.Getenv("MODEL_CREDENTIAL_ENCRYPTION_KEY_PREVIOUS")
	if dsn == "" || currentKey == "" || previousKey == "" {
		return errors.New("MYSQL_DSN and both model credential encryption keys are required")
	}
	db, err := mysqlplatform.Open(ctx, dsn, "", false)
	if err != nil {
		return errors.New("configured MySQL database is unavailable or its schema is not migrated")
	}
	defer db.Close()

	service := modelcredential.NewService(db, modelcredential.Options{
		EncryptionKey:         currentKey,
		PreviousEncryptionKey: previousKey,
	})
	rotated, err := service.RotateAll(ctx)
	if err != nil {
		return errors.New("model credential rotation failed; verify that the keys are distinct and the database is available")
	}
	fmt.Printf("rotated credential rows: %d\n", rotated)
	return nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
