package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"careerlab/server/internal/bootstrap"
)

func main() {
	if err := run(); err != nil {
		slog.Error("api_startup_failed", "error", err.Error())
		os.Exit(1)
	}
}
func run() error {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	slog.SetDefault(logger)
	cfg, err := bootstrap.ConfigFromEnv()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	runtime, err := bootstrap.New(ctx, cfg, logger)
	if err != nil {
		return err
	}
	defer func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		runtime.Close(shutdown)
	}()
	server := &http.Server{Addr: cfg.Address, Handler: runtime.Handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
	workersDone := make(chan struct{})
	go func() { defer close(workersDone); runtime.RunWorkers(ctx) }()
	serverDone := make(chan error, 1)
	go func() { serverDone <- server.ListenAndServe() }()
	logger.Info("api_started", "address", cfg.Address, "storage", "mysql", "redis", true, "judge", runtime.API.JudgeConfigured(), "rabbitmq", cfg.RabbitURL != "")
	select {
	case err = <-serverDone:
		stop()
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if closeErr := server.Shutdown(shutdown); closeErr != nil {
		server.Close()
		return closeErr
	}
	select {
	case <-workersDone:
	case <-shutdown.Done():
		return shutdown.Err()
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
