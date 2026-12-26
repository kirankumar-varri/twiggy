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
	cfg            platform.Config
	logger         *slog.Logger
	store          *commerce.MemoryStore
	authStore      auth.Authenticator
	workOSVerifier *auth.WorkOSJWTVerifier
	api            resolver.CommerceAPI
	approvals      *approval.Service
	engine         *commerce.Engine
	sessions       agent.SessionStore
	handler        http.Handler
	dbBacked       bool
	closeDB        func()
}

func buildServer(cfg platform.Config, logger *slog.Logger) *serverDeps {
	deps, err := buildServerWithProviderE(cfg, logger, nil)
	if err != nil {
		logger.Error("server initialization failed", "error", err.Error())
		os.Exit(1)
	}
	return deps
}

func buildServerWithProvider(cfg platform.Config, logger *slog.Logger, provider agent.Provider) *serverDeps {
	deps, err := buildServerWithProviderE(cfg, logger, provider)
	if err != nil {
		logger.Error("server initialization failed", "error", err.Error())
		os.Exit(1)
	}
	return deps
}

func buildServerWithProviderE(cfg platform.Config, logger *slog.Logger, provider agent.Provider) (*serverDeps, error) {
	sessions := agent.SessionStore(agent.NewMemorySessionStore())

	if provider == nil && os.Getenv("GEMINI_API_KEY") != "" && os.Getenv("GEMINI_MODEL") != "" {
		if gp, err := agent.NewGeminiProviderFromEnv(); err == nil {
			provider = gp
		} else {
			logger.Warn("gemini provider init failed", "error", err.Error())
		}
	}

	ipLimiter := httpx.NewRateLimiter(cfg.RateLimitPerMin, time.Minute)
	evalLimiter := httpx.NewRateLimiter(cfg.EvalRateLimitPerMin, time.Minute)
	googleAuthLimiter := httpx.NewRateLimiter(20, time.Minute)
	googleVerifier := auth.NewGoogleIDTokenVerifier(cfg.GoogleClientIDs)
	evalCfg := auth.EvalTokenConfig{
		Enabled:        cfg.EvalEnabled,
		MaxActiveUsers: cfg.EvalMaxActiveUsers,
		TokenTTL:       cfg.EvalTokenTTL,
		AllowIP:        func(ip string) bool { return evalLimiter.Allow("eval:" + ip) },
	}

	var (
		memStore    *commerce.MemoryStore
		memApprovs  *approval.Service
		memEngine   *commerce.Engine
		authBackend auth.Authenticator
		extAuth     auth.ExternalAuthStore
		workOSStore auth.WorkOSIdentityStore
		commerceAPI resolver.CommerceAPI
		gqlAuth     resolver.AuthAPI
		evalHandler http.HandlerFunc
		readyFn     func() bool
		dbPing      func(context.Context) error
		closeDB     func()
		dbBacked    bool
	)

	if strings.TrimSpace(cfg.DatabaseURL) != "" {
		pool, dbErr := platform.OpenDB(context.Background(), cfg.DatabaseURL)
		if dbErr != nil {
			return nil, dbErr
		}
		pgAuth := auth.NewPostgresStore(pool, auth.NewPasswordHasher())
		pgApprovals := approval.NewPostgresService(pool)
		pgStore := commerce.NewPostgresStore(pool, pgApprovals, cfg.SimSpeed)

		authBackend = pgAuth
		extAuth = pgAuth
		workOSStore = pgAuth
		commerceAPI = pgStore
		gqlAuth = resolver.PostgresAuthAdapter{Store: pgAuth}
		evalHandler = auth.EvalTokenHandlerPG(pgAuth, evalCfg)
		sessions = agent.NewPostgresSessionStore(pool)
		dbPing = pool.Ping
		closeDB = pool.Close
		dbBacked = true
		readyFn = func() bool {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if err := pool.Ping(ctx); err != nil {
				return false
			}
			n, err := pgStore.RestaurantCount(ctx)
			return err == nil && n > 0
		}
		logger.Info("storage mode initialized", "backend", "postgres")
	} else {
		memStore = commerce.NewMemoryStore()
		memAuth := auth.NewMemoryStore(auth.NewPasswordHasher(), memStore)
		memAuth.SetUserCreatedHook(func(u domain.User) {
			memStore.UpsertUser(u)
		})
		memApprovs = approval.NewService(memStore)
		memEngine = commerce.NewEngine(memStore, memApprovs, cfg.SimSpeed)

		// Load dataset opportunistically when present on disk (non-fatal for empty test runs).
		ready, rCount, dCount, err := loadDatasetIfPresent(cfg.DataDir, memStore)
		if err != nil {
			logger.Warn("dataset preload failed", "error", err.Error())
		} else if ready {
			logger.Info("dataset preloaded", "restaurants", rCount, "dishes", dCount)
		}

		authBackend = memAuth
		extAuth = memAuth
		workOSStore = memAuth
		commerceAPI = memEngine
		gqlAuth = resolver.MemoryAuthAdapter{Store: memAuth}
		evalHandler = auth.EvalTokenHandler(memAuth, evalCfg)
		readyFn = func() bool { return ready }
		logger.Info("storage mode initialized", "backend", "memory")
	}

	mcpAdapter := mcpCommerceAdapter{api: commerceAPI}
	workOSVerifier := auth.NewWorkOSJWTVerifier(cfg.MCPOAuthIssuer, cfg.MCPOAuthResourceURL)
	// Always include local Expo web dev origins without altering non-MCP connector isolation.
	baseOrigins := append([]string(nil), cfg.AllowedOrigins...)
	for _, devOrigin := range []string{"http://localhost:8081", "http://localhost:19006"} {
		exists := false
		for _, o := range baseOrigins {
			if strings.EqualFold(strings.TrimSpace(o), devOrigin) {
				exists = true
				break
			}
		}
		if !exists {
			baseOrigins = append(baseOrigins, devOrigin)
		}
	}
	mcpAllowedOrigins := append([]string(nil), baseOrigins...)
	if workOSVerifier.Enabled() {
		// Exact-match origins for hosted MCP connectors only (never wildcard; never widens /api/me or /agent/stream).
		for _, connectorOrigin := range []string{"https://chatgpt.com", "https://claude.ai"} {
			exists := false
			for _, o := range mcpAllowedOrigins {
				if strings.EqualFold(strings.TrimSpace(o), connectorOrigin) {
					exists = true
					break
				}
			}
			if !exists {
				mcpAllowedOrigins = append(mcpAllowedOrigins, connectorOrigin)
			}
		}
	}
	mcpAuth := auth.Authenticator(authBackend)
	mcpOpts := []mcp.Option{
		mcp.WithResourceReader(mcpAdapter),
		mcp.WithAllowedHosts(cfg.AllowedHosts),
		mcp.WithAllowedOrigins(mcpAllowedOrigins),
		mcp.WithLogger(logger),
		mcp.WithMaxBodyBytes(cfg.MaxBodyBytes),
	}
	if workOSVerifier.Enabled() {
		mcpAuth = auth.NewMCPAuthenticator(authBackend, workOSVerifier, workOSStore)
		if metaURL := workOSVerifier.ResourceMetadataURL(); metaURL != "" {
			mcpOpts = append(mcpOpts, mcp.WithResourceMetadataURL(metaURL))
		}
	}
	mcpOpts = append(mcpOpts, mcp.WithAuthenticator(mcpAuthAdapter{auth: mcpAuth}))

	mcpHandler := mcp.NewServer(mcpAdapter, mcpOpts...)

	deps := &serverDeps{
		cfg:            cfg,
		logger:         logger,
		store:          memStore,
		authStore:      authBackend,
		workOSVerifier: workOSVerifier,
		api:            commerceAPI,
		approvals:      memApprovs,
		engine:         memEngine,
		sessions:       sessions,
		dbBacked:       dbBacked,
		closeDB:        closeDB,
	}

	// Advertise OAuth scopes matching WorkOS AuthKit's authorization-server metadata
	// (including offline_access for refresh tokens). Internal app/PAT scopes stay on auth.DefaultUserScopes.
	oauthScopes := []string{"openid", "profile", "email", "offline_access"}
	metadataHandler := auth.ProtectedResourceMetadataHandler(cfg.MCPOAuthIssuer, cfg.MCPOAuthResourceURL, oauthScopes)

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", healthzHandler(dbPing))
	mux.HandleFunc("/readyz", httpx.Readyz(readyFn))
	mux.HandleFunc("/api/eval/token", evalHandler)
	mux.HandleFunc("/api/auth/google", auth.GoogleAuthHandler(extAuth, googleVerifier, func(ip string) bool {
		return googleAuthLimiter.Allow("gauth:" + ip)
	}))
	// WorkOS AuthKit hosted sign-in. /auth/login is the public Initiate login URI;
	// the callback is mounted at the path of WORKOS_REDIRECT_URI (default /auth/callback).
	authKit := auth.NewAuthKitHandlers(auth.AuthKitConfig{
		APIKey:      cfg.WorkOSAPIKey,
		ClientID:    cfg.WorkOSClientID,
		RedirectURI: cfg.WorkOSRedirectURI,
	}, extAuth, func(ip string) bool {
		return googleAuthLimiter.Allow("authkit:" + ip)
	})
	authKitCallbackPath := authKit.CallbackPath()
	switch authKitCallbackPath {
	case "/auth/login", "/auth/logout":
		logger.Warn("WORKOS_REDIRECT_URI path collides with an AuthKit route; using /auth/callback", "path", authKitCallbackPath)
		authKitCallbackPath = "/auth/callback"
	}
	if authKitCallbackPath == "" || authKitCallbackPath == "/" {
		authKitCallbackPath = "/auth/callback"
	}
	mux.HandleFunc("/auth/login", authKit.Login)
	mux.HandleFunc(authKitCallbackPath, authKit.Callback)
	mux.HandleFunc("/auth/logout", authKit.Logout)
	mux.HandleFunc("/.well-known/oauth-protected-resource", metadataHandler)
	mux.HandleFunc("/.well-known/oauth-protected-resource/mcp", metadataHandler)
	mux.Handle("/mcp", mcpHandler)
	mux.Handle("/graphql", resolver.NewExecutableHandler(
		commerceAPI,
		gqlAuth,
		authBackend,
		twiggygql.DefaultGuardConfig(),
	))
	mux.Handle("/agent/stream", httpx.Chain(
		newAgentStreamHandler(deps, provider, sessions, cfg.AllowedHosts, baseOrigins),
		httpx.OriginHostGuard(cfg.AllowedHosts, baseOrigins),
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
		httpx.OriginHostGuard(cfg.AllowedHosts, baseOrigins),
		auth.BearerMiddleware(authBackend),
	)
	mux.Handle("/api/me", protected)

	handler := httpx.Chain(
		mux,
		httpx.RequestID,
		httpx.Recover(logger),
		httpx.SecurityHeaders,
		mcpScopedCORS(baseOrigins, mcpAllowedOrigins),
		httpx.BodyLimit(cfg.MaxBodyBytes),
		ipLimiter.Middleware,
	)

	deps.handler = handler
	return deps, nil
}

// mcpScopedCORS applies mcpOrigins only to /mcp and RFC 9728 metadata routes so
// hosted OAuth connectors (e.g. exact https://chatgpt.com, https://claude.ai) can
// complete CORS preflight without widening CORS on /graphql, /agent/stream, or /api/me.
// Both scopes accept HTTPS *.expo.app origins via httpx.IsAllowedOrigin.
func mcpScopedCORS(baseOrigins, mcpOrigins []string) func(http.Handler) http.Handler {
	baseMW := httpx.CORS(baseOrigins)
	mcpSet := make(map[string]bool, len(mcpOrigins))
	for _, o := range mcpOrigins {
		if t := strings.ToLower(strings.TrimSpace(o)); t != "" {
			mcpSet[t] = true
		}
	}
	return func(next http.Handler) http.Handler {
		baseHandler := baseMW(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := r.URL.Path
			if p != "/mcp" && p != "/.well-known/oauth-protected-resource" && p != "/.well-known/oauth-protected-resource/mcp" {
				baseHandler.ServeHTTP(w, r)
				return
			}
			origin := strings.TrimSpace(r.Header.Get("Origin"))
			allowed := origin != "" && httpx.IsAllowedOrigin(origin, mcpSet)
			if allowed {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Set("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Accept, MCP-Protocol-Version, Mcp-Session-Id, X-Request-Id")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Expose-Headers", "Mcp-Session-Id, WWW-Authenticate")
			}
			if r.Method == http.MethodOptions {
				if origin != "" && !allowed {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusForbidden)
					_ = json.NewEncoder(w).Encode(domain.NewError(domain.ErrForbidden, "origin not allowed"))
					return
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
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
		WriteTimeout:      0, // SSE streams (/agent/stream) require no fixed server write deadline; per-turn context bounds execution.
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
