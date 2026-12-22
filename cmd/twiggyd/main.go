package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/kirankumar-varri/twiggy/graph/resolver"
	"github.com/kirankumar-varri/twiggy/internal/agent"
	"github.com/kirankumar-varri/twiggy/internal/approval"
	"github.com/kirankumar-varri/twiggy/internal/auth"
	"github.com/kirankumar-varri/twiggy/internal/commerce"
	"github.com/kirankumar-varri/twiggy/internal/domain"
	twiggygql "github.com/kirankumar-varri/twiggy/internal/graphql"
	"github.com/kirankumar-varri/twiggy/internal/httpx"
	"github.com/kirankumar-varri/twiggy/internal/mcp"
	"github.com/kirankumar-varri/twiggy/internal/platform"
)

type serverDeps struct {
	cfg       platform.Config
	logger    *slog.Logger
	store     *commerce.MemoryStore
	authStore *auth.MemoryStore
	approvals *approval.Service
	engine    *commerce.Engine
	sessions  *agent.MemorySessionStore
	handler   http.Handler
	closeDB   func()
}

func buildServer(cfg platform.Config, logger *slog.Logger) *serverDeps {
	return buildServerWithProvider(cfg, logger, nil)
}

func buildServerWithProvider(cfg platform.Config, logger *slog.Logger, provider agent.Provider) *serverDeps {
	store := commerce.NewMemoryStore()
	authStore := auth.NewMemoryStore(auth.NewPasswordHasher(), store)
	authStore.SetUserCreatedHook(func(u domain.User) {
		store.UpsertUser(u)
	})
	approvals := approval.NewService(store)
	engine := commerce.NewEngine(store, approvals, cfg.SimSpeed)
	sessions := agent.NewMemorySessionStore()

	if provider == nil && os.Getenv("GEMINI_API_KEY") != "" && os.Getenv("GEMINI_MODEL") != "" {
		if gp, err := agent.NewGeminiProviderFromEnv(); err == nil {
			provider = gp
		} else {
			logger.Warn("gemini provider init failed", "error", err.Error())
		}
	}

	// Load dataset opportunistically when present on disk (non-fatal for empty test runs).
	ready, rCount, dCount, err := loadDatasetIfPresent(cfg.DataDir, store)
	if err != nil {
		logger.Warn("dataset preload failed", "error", err.Error())
	} else if ready {
		logger.Info("dataset preloaded", "restaurants", rCount, "dishes", dCount)
	}

	ipLimiter := httpx.NewRateLimiter(cfg.RateLimitPerMin, time.Minute)
	evalLimiter := httpx.NewRateLimiter(cfg.EvalRateLimitPerMin, time.Minute)

	mcpAdapter := mcpCommerceAdapter{engine: engine, store: store}
	mcpHandler := mcp.NewServer(
		mcpAdapter,
		mcp.WithAuthenticator(mcpAuthAdapter{store: authStore}),
		mcp.WithResourceReader(mcpAdapter),
		mcp.WithAllowedHosts(cfg.AllowedHosts),
		mcp.WithAllowedOrigins(cfg.AllowedOrigins),
		mcp.WithLogger(logger),
		mcp.WithMaxBodyBytes(cfg.MaxBodyBytes),
	)

	deps := &serverDeps{
		cfg:       cfg,
		logger:    logger,
		store:     store,
		authStore: authStore,
		approvals: approvals,
		engine:    engine,
		sessions:  sessions,
	}

	var (
		dbPing  func(context.Context) error
		closeDB func()
	)
	if cfg.DatabaseURL != "" {
		pool, dbErr := platform.OpenDB(context.Background(), cfg.DatabaseURL)
		if dbErr != nil {
			logger.Warn("database pool init failed for healthz", "error", dbErr.Error())
			dbPing = func(context.Context) error { return dbErr }
		} else {
			dbPing = pool.Ping
			closeDB = pool.Close
		}
	}
	deps.closeDB = closeDB

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", healthzHandler(dbPing))
	mux.HandleFunc("/readyz", httpx.Readyz(func() bool { return ready }))
	mux.HandleFunc("/api/eval/token", auth.EvalTokenHandler(authStore, auth.EvalTokenConfig{
		Enabled:        cfg.EvalEnabled,
		MaxActiveUsers: cfg.EvalMaxActiveUsers,
		TokenTTL:       cfg.EvalTokenTTL,
		AllowIP:        func(ip string) bool { return evalLimiter.Allow("eval:" + ip) },
	}))
	mux.Handle("/mcp", mcpHandler)
	mux.Handle("/graphql", resolver.NewExecutableHandler(
		engine,
		resolver.MemoryAuthAdapter{Store: authStore},
		authStore,
		twiggygql.DefaultGuardConfig(),
	))
	mux.Handle("/agent/stream", httpx.Chain(
		newAgentStreamHandler(deps, provider, sessions, cfg.AllowedHosts, cfg.AllowedOrigins),
		httpx.OriginHostGuard(cfg.AllowedHosts, cfg.AllowedOrigins),
	))

	// Protected identity check route.
	protected := httpx.Chain(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, _ := auth.PrincipalFromContext(r.Context())
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{
				"status":  "mounted",
				"user_id": p.UserID,
				"path":    strings.TrimSpace(r.URL.Path),
			})
		}),
		httpx.OriginHostGuard(cfg.AllowedHosts, cfg.AllowedOrigins),
		auth.BearerMiddleware(authStore),
	)
	mux.Handle("/api/me", protected)

	handler := httpx.Chain(
		mux,
		httpx.RequestID,
		httpx.Recover(logger),
		httpx.SecurityHeaders,
		httpx.CORS(cfg.AllowedOrigins),
		httpx.BodyLimit(cfg.MaxBodyBytes),
		ipLimiter.Middleware,
	)

	deps.handler = handler
	return deps
}

func healthzHandler(ping func(context.Context) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if ping == nil {
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "db": "memory"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := ping(ctx); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "degraded", "db": "error"})
			return
		}
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "db": "ok"})
	}
}

func main() {
	cfg := platform.LoadConfig()
	logger := platform.NewLogger(os.Stdout, slog.LevelInfo)
	deps := buildServer(cfg, logger)
	if deps.closeDB != nil {
		defer deps.closeDB()
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           deps.handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		logger.Info("twiggyd listening", "addr", srv.Addr, "eval_enabled", cfg.EvalEnabled)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("server error", "error", err.Error())
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}
