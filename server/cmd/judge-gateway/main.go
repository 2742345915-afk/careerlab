// judge-gateway is execution infrastructure, not another CareerLab business
// service. It only translates a fixed protocol to a separately isolated Judge0.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"careerlab/server/internal/judgegateway"
	"careerlab/server/internal/platform/telemetry"
)

func main() {
	integer := func(key string) int { value, _ := strconv.Atoi(os.Getenv(key)); return value }
	cfg := judgegateway.Config{Token: os.Getenv("JUDGE_GATEWAY_TOKEN"), Judge0URL: os.Getenv("JUDGE0_URL"), Judge0Token: os.Getenv("JUDGE0_TOKEN"), RedisURL: os.Getenv("JUDGE_GATEWAY_REDIS_URL"), GoRuntime: os.Getenv("JUDGE_GO_RUNTIME"), JavaScriptRuntime: os.Getenv("JUDGE_JS_RUNTIME"), GoLanguageID: integer("JUDGE0_GO_LANGUAGE_ID"), JavaScriptLanguageID: integer("JUDGE0_JS_LANGUAGE_ID"), GoLanguageName: os.Getenv("JUDGE0_GO_LANGUAGE_NAME"), JavaScriptLanguageName: os.Getenv("JUDGE0_JS_LANGUAGE_NAME")}
	g, err := judgegateway.New(cfg)
	if err != nil {
		log.Fatal("Judge gateway configuration invalid")
	}
	defer g.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	shutdownTracing, traceErr := telemetry.Setup(ctx, os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"))
	if traceErr != nil {
		log.Fatal("Judge gateway telemetry configuration invalid")
	}
	defer shutdownTracing(context.Background())
	check, cancel := context.WithTimeout(ctx, 15*time.Second)
	err = g.Check(check)
	cancel()
	if err != nil {
		log.Fatal("Judge gateway dependencies/runtime unavailable")
	}
	address := os.Getenv("JUDGE_GATEWAY_ADDR")
	if address == "" {
		address = "127.0.0.1:8090"
	}
	srv := &http.Server{Addr: address, Handler: telemetry.HTTPMiddleware(g.Handler()), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	go func() { _ = g.Run(ctx) }()
	go func() {
		<-ctx.Done()
		shutdown, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		_ = srv.Shutdown(shutdown)
	}()
	if err = srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal("Judge gateway HTTP server stopped")
	}
}
