// Package bootstrap composes process-local business modules and bounded loops.
package bootstrap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"careerlab/server/internal/app"
	"careerlab/server/internal/modules/admin"
	"careerlab/server/internal/modules/coding"
	"careerlab/server/internal/modules/documentfile"
	"careerlab/server/internal/modules/knowledge"
	"careerlab/server/internal/modules/memory"
	"careerlab/server/internal/modules/modelregistry"
	"careerlab/server/internal/modules/practice"
	"careerlab/server/internal/modules/retrieval"
	"careerlab/server/internal/platform/cache"
	"careerlab/server/internal/platform/judge"
	"careerlab/server/internal/platform/outbox"
	"careerlab/server/internal/platform/telemetry"
	"github.com/gin-gonic/gin"
)

type Config struct {
	Address, MySQLDSN, MigrationDSN, RedisURL, RabbitURL, ServiceToken string
	JudgeURL, JudgeToken, JudgeGoRuntime, JudgeJSRuntime, OTLPEndpoint string
	Origins                                                            []string
	RunMigrations, SecureCookies                                       bool
}

func ConfigFromEnv() (Config, error) {
	c := Config{Address: env("GO_ADDR", "127.0.0.1:8080"), MySQLDSN: os.Getenv("MYSQL_DSN"), MigrationDSN: os.Getenv("MYSQL_MIGRATION_DSN"), RedisURL: os.Getenv("REDIS_URL"), RabbitURL: os.Getenv("RABBITMQ_URL"), ServiceToken: os.Getenv("SERVICE_TOKEN"), JudgeURL: os.Getenv("JUDGE_URL"), JudgeToken: os.Getenv("JUDGE_TOKEN"), JudgeGoRuntime: os.Getenv("JUDGE_GO_RUNTIME"), JudgeJSRuntime: os.Getenv("JUDGE_JS_RUNTIME"), OTLPEndpoint: os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT")}
	var err error
	c.RunMigrations, err = strconv.ParseBool(env("RUN_MIGRATIONS", "false"))
	if err != nil {
		return c, errors.New("RUN_MIGRATIONS must be true or false")
	}
	c.SecureCookies, err = strconv.ParseBool(env("COOKIE_SECURE", "false"))
	if err != nil {
		return c, errors.New("COOKIE_SECURE must be true or false")
	}
	for _, origin := range strings.Split(env("ALLOWED_ORIGINS", "http://localhost:3001,http://127.0.0.1:3001,http://localhost:3004,http://127.0.0.1:3004"), ",") {
		if origin = strings.TrimSpace(origin); origin != "" {
			c.Origins = append(c.Origins, origin)
		}
	}
	if c.MySQLDSN == "" || c.RedisURL == "" {
		return c, errors.New("MYSQL_DSN and REDIS_URL are required; runtime never falls back to a JSON database")
	}
	if len(c.ServiceToken) < 24 {
		return c, errors.New("SERVICE_TOKEN must contain at least 24 characters")
	}
	return c, nil
}
func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

type Runtime struct {
	API           *app.Server
	Handler       http.Handler
	limiter       *cache.Limiter
	workers       []func(context.Context) error
	shutdownTrace func(context.Context) error
	logger        *slog.Logger
}

func New(ctx context.Context, cfg Config, logger *slog.Logger) (*Runtime, error) {
	if cfg.MySQLDSN == "" || cfg.RedisURL == "" {
		return nil, errors.New("MySQL and Redis configuration required")
	}
	api, err := app.New(app.Config{DatabaseDSN: cfg.MySQLDSN, MigrationDSN: cfg.MigrationDSN, RunMigrations: cfg.RunMigrations, ServiceToken: cfg.ServiceToken, AllowedOrigins: cfg.Origins, SecureCookies: cfg.SecureCookies})
	if err != nil {
		return nil, err
	}
	limiter, err := cache.NewLimiter(cfg.RedisURL)
	if err != nil {
		api.Close()
		return nil, errors.New("invalid Redis configuration")
	}
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	err = limiter.Ping(pingCtx)
	cancel()
	if err != nil {
		api.Close()
		limiter.Close()
		return nil, errors.New("Redis unavailable at startup")
	}
	shutdown, err := telemetry.Setup(ctx, cfg.OTLPEndpoint)
	if err != nil {
		api.Close()
		limiter.Close()
		return nil, err
	}
	runtime := &Runtime{API: api, limiter: limiter, shutdownTrace: shutdown, logger: logger}
	if cfg.JudgeURL != "" {
		port, err := judge.NewHTTP(cfg.JudgeURL, cfg.JudgeToken, nil)
		if err != nil {
			runtime.Close(ctx)
			return nil, err
		}
		service, err := coding.NewService(api.Pool(), port, coding.Options{GoRuntimeVersion: cfg.JudgeGoRuntime, JavaScriptRuntimeVersion: cfg.JudgeJSRuntime})
		if err != nil {
			runtime.Close(ctx)
			return nil, err
		}
		api.ConfigureJudge(service)
		runtime.workers = append(runtime.workers, service.Run)
	}
	if cfg.RabbitURL != "" {
		runtime.workers = append(runtime.workers, outbox.NewWorker(api.Pool(), cfg.RabbitURL).Run)
	}
	practiceService := &practice.Service{Pool: api.Pool(), Sources: api}
	sources := sourcePort{api: api, practice: practiceService}
	practiceHandler := practice.New(api.Pool(), api.Authenticate, api)
	memoryHandler := memory.New(api.Pool(), api.Authenticate, sources)
	adminHandler := admin.New(api.Pool(), api.Authenticate)
	modelRunsHandler := modelregistry.New(api.Pool(), api.Authenticate, cfg.ServiceToken)
	documentFilesHandler := documentfile.New(api.Pool(), api.Authenticate)
	retrievalHandler := retrieval.New(api.Pool(), api.Authenticate, cfg.ServiceToken)
	indexWorker := &knowledge.IndexWorker{DB: api.Pool()}
	runtime.workers = append(runtime.workers, func(ctx context.Context) error { indexWorker.Run(ctx); return nil })
	if email := os.Getenv("BOOTSTRAP_ADMIN_EMAIL"); email != "" {
		if err := admin.Bootstrap(ctx, api.Pool(), email); err != nil {
			runtime.Close(ctx)
			return nil, errors.New("explicit bootstrap admin account is unavailable")
		}
	}
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.SetTrustedProxies(nil)
	router.Use(gin.CustomRecovery(func(c *gin.Context, _ any) {
		c.AbortWithStatusJSON(500, gin.H{"error": gin.H{"code": "INTERNAL_ERROR", "message": "服务处理失败"}})
	}), telemetry.Middleware(logger), runtime.guard(cfg))
	router.GET("/api/v1/internal/model-context", gin.WrapH(modelContextHandler(api, &memory.Service{DB: api.Pool(), Sources: sources}, cfg.ServiceToken)))
	router.GET("/api/v1/health", func(c *gin.Context) {
		check, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		dbOK := api.Pool().PingContext(check) == nil
		redisOK := limiter.Ping(check) == nil
		status := http.StatusOK
		if !dbOK || !redisOK {
			status = http.StatusServiceUnavailable
		}
		c.JSON(status, gin.H{"status": map[bool]string{true: "ok", false: "degraded"}[dbOK && redisOK], "version": "0.2.0", "storage": "mysql", "databaseAvailable": dbOK, "redisAvailable": redisOK, "judgeConfigured": api.JudgeConfigured(), "modelConfigured": false, "outboxWorkerConfigured": cfg.RabbitURL != ""})
	})
	router.POST("/api/v1/internal/quotas/model", func(c *gin.Context) {
		if c.GetHeader("X-Service-Token") != cfg.ServiceToken {
			c.AbortWithStatusJSON(403, gin.H{"error": gin.H{"code": "SERVICE_AUTH_REQUIRED", "message": "内部服务身份无效"}})
			return
		}
		uid, err := api.Authenticate(c.Request)
		if err != nil {
			c.AbortWithStatusJSON(401, gin.H{"error": gin.H{"code": "UNAUTHENTICATED", "message": "请先登录"}})
			return
		}
		d, err := limiter.Allow(c.Request.Context(), "model:account:"+opaque(uid), 100, 24*time.Hour, true)
		if err != nil {
			c.AbortWithStatusJSON(503, gin.H{"error": gin.H{"code": "QUOTA_UNAVAILABLE", "message": "共享额度暂不可用，已保存内容仍保留"}})
			return
		}
		if !d.Allowed {
			c.AbortWithStatusJSON(429, gin.H{"error": gin.H{"code": "MODEL_BUDGET_EXHAUSTED", "message": "今日模型运行额度已用完"}})
			return
		}
		c.JSON(200, gin.H{"allowed": true, "remaining": d.Remaining})
	})
	router.POST("/api/v1/internal/model-lease", func(c *gin.Context) {
		if c.GetHeader("X-Service-Token") != cfg.ServiceToken {
			c.AbortWithStatusJSON(403, gin.H{"error": gin.H{"code": "SERVICE_AUTH_REQUIRED"}})
			return
		}
		uid, err := api.Authenticate(c.Request)
		if err != nil {
			c.AbortWithStatusJSON(401, gin.H{"error": gin.H{"code": "UNAUTHENTICATED"}})
			return
		}
		var b struct {
			Action string `json:"action"`
			Token  string `json:"token"`
		}
		if c.ShouldBindJSON(&b) != nil || len(b.Token) < 8 || len(b.Token) > 128 {
			c.AbortWithStatusJSON(400, gin.H{"error": gin.H{"code": "INVALID_LEASE"}})
			return
		}
		if b.Action == "RELEASE" {
			if err := limiter.ReleaseModel(c.Request.Context(), opaque(uid), b.Token); err != nil {
				c.AbortWithStatusJSON(503, gin.H{"error": gin.H{"code": "QUOTA_UNAVAILABLE"}})
				return
			}
			c.JSON(200, gin.H{"released": true})
			return
		}
		if b.Action != "ACQUIRE" {
			c.AbortWithStatusJSON(400, gin.H{"error": gin.H{"code": "INVALID_LEASE"}})
			return
		}
		ok, err := limiter.AcquireModel(c.Request.Context(), opaque(uid), b.Token)
		if err != nil {
			c.AbortWithStatusJSON(503, gin.H{"error": gin.H{"code": "QUOTA_UNAVAILABLE"}})
			return
		}
		if !ok {
			c.AbortWithStatusJSON(409, gin.H{"error": gin.H{"code": "RUN_IN_PROGRESS", "message": "本账号已有模型运行，请稍后重试"}})
			return
		}
		c.JSON(200, gin.H{"acquired": true})
	})
	router.NoRoute(func(c *gin.Context) {
		// Gin initializes NoRoute with 404. Delegated net/http handlers rely on
		// the standard implicit 200 when writing a successful response body.
		c.Status(http.StatusOK)
		path := c.Request.URL.Path
		if strings.HasPrefix(path, "/api/v1/resumes/") && (strings.HasSuffix(path, "/file") || strings.HasSuffix(path, "/file/content")) {
			documentFilesHandler.ServeHTTP(c.Writer, c.Request)
			return
		}
		if path == "/api/v1/internal/model-runs" {
			modelRunsHandler.ServeHTTP(c.Writer, c.Request)
			return
		}
		if strings.HasPrefix(path, "/api/v1/admin/") {
			adminHandler.ServeHTTP(c.Writer, c.Request)
			return
		}
		if path == "/api/v1/knowledge/search" {
			retrievalHandler.ServeHTTP(c.Writer, c.Request)
			return
		}
		if path == "/api/v1/memory" || strings.HasPrefix(path, "/api/v1/memory/") {
			memoryHandler.ServeHTTP(c.Writer, c.Request)
			return
		}
		if path == "/api/v1/practices" || strings.HasPrefix(path, "/api/v1/practices/") || path == "/api/v1/notifications" || strings.HasPrefix(path, "/api/v1/notifications/") {
			practiceHandler.ServeHTTP(c.Writer, c.Request)
			return
		}
		api.ServeHTTP(c.Writer, c.Request)
	})
	runtime.Handler = router
	return runtime, nil
}

type sourcePort struct {
	api      *app.Server
	practice *practice.Service
}

func (p sourcePort) ValidateMemorySource(ctx context.Context, uid string, ref memory.SourceRef) error {
	if ref.Kind == "PRACTICE_FEEDBACK" {
		return p.practice.ValidateFeedbackSource(ctx, uid, ref.ID, ref.Version)
	}
	return p.api.ValidateMemorySource(ctx, uid, ref)
}
func opaque(value string) string {
	hash := sha256.Sum256([]byte(value))
	return hex.EncodeToString(hash[:])
}
func (r *Runtime) guard(cfg Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Cache-Control", "no-store")
		if c.Request.Method != "GET" && c.Request.Method != "HEAD" {
			origin := c.GetHeader("Origin")
			allowed := origin == ""
			for _, v := range cfg.Origins {
				if v == origin {
					allowed = true
				}
			}
			if !allowed || (origin == "" && c.GetHeader("Sec-Fetch-Site") == "cross-site") {
				c.AbortWithStatusJSON(403, gin.H{"error": gin.H{"code": "ORIGIN_DENIED", "message": "请求来源未获准"}})
				return
			}
		}
		if c.Request.URL.Path == "/api/v1/auth/login" || c.Request.URL.Path == "/api/v1/auth/register" {
			ip, _, _ := net.SplitHostPort(c.Request.RemoteAddr)
			d, err := r.limiter.Allow(c.Request.Context(), "auth:ip:"+opaque(ip), 30, time.Minute, false)
			if err != nil || !d.Allowed {
				c.Header("Retry-After", "60")
				c.AbortWithStatusJSON(429, gin.H{"error": gin.H{"code": "RATE_LIMITED", "message": "尝试过于频繁，请稍后重试"}})
				return
			}
		}
		c.Next()
	}
}
func (r *Runtime) RunWorkers(ctx context.Context) {
	var wg sync.WaitGroup
	for _, worker := range r.workers {
		wg.Add(1)
		go func(run func(context.Context) error) {
			defer wg.Done()
			if err := run(ctx); err != nil && ctx.Err() == nil {
				r.logger.Error("background_worker_stopped", "error_kind", "worker_failure")
			}
		}(worker)
	}
	wg.Wait()
}
func (r *Runtime) Close(ctx context.Context) {
	r.limiter.Close()
	r.API.Close()
	if r.shutdownTrace != nil {
		r.shutdownTrace(ctx)
	}
}
