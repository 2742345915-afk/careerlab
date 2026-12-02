package bootstrap

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"testing"
	"time"
)

// This entry point exists only in a go test -c fixture binary. The production
// cmd/api binary never reads fixture URLs or accepts provider URL overrides.
func TestMain(m *testing.M) {
	if os.Getenv("CAREERLAB_BYOK_HTTP_FIXTURE") != "true" {
		os.Exit(m.Run())
	}
	cfg, err := ConfigFromEnv()
	if err != nil {
		os.Stderr.WriteString("BYOK fixture startup configuration failed\n")
		os.Exit(1)
	}
	cfg.ModelProviderBaseURLs = map[string]string{"OPENAI": os.Getenv("BYOK_FIXTURE_BASE_URL")}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	runtime, err := New(ctx, cfg, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err != nil {
		os.Stderr.WriteString("BYOK fixture startup failed\n")
		os.Exit(1)
	}
	server := &http.Server{Addr: cfg.Address, Handler: runtime.Handler, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		server.Shutdown(shutdown)
	}()
	err = server.ListenAndServe()
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	runtime.Close(shutdown)
	if err != nil && err != http.ErrServerClosed {
		os.Stderr.WriteString("BYOK fixture HTTP server failed\n")
		os.Exit(1)
	}
	os.Exit(0)
}
