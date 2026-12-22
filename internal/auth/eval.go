package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/domain"
)

// EvalTokenConfig configures POST /api/eval/token.
type EvalTokenConfig struct {
	Enabled        bool
	MaxActiveUsers int
	TokenTTL       time.Duration
	AllowIP        func(ip string) bool
}

type evalTokenRequest struct {
	Diet         string   `json:"diet"`
	Allergens    []string `json:"allergens"`
	City         string   `json:"city"`
	BudgetINR    *int64   `json:"budget_inr"`
	ApprovalMode string   `json:"approval_mode"`
}

type evalTokenResponse struct {
	Token     string    `json:"token"`
	UserID    string    `json:"user_id"`
	ExpiresAt time.Time `json:"expires_at"`
}

type evalCreatorFunc func(ctx context.Context, profile domain.User, ttl time.Duration, maxActive int) (domain.User, string, time.Time, error)

// EvalTokenHandler returns the HTTP handler for POST /api/eval/token backed by MemoryStore.
func EvalTokenHandler(store *MemoryStore, cfg EvalTokenConfig) http.HandlerFunc {
	return newEvalTokenHandler(func(_ context.Context, profile domain.User, ttl time.Duration, maxActive int) (domain.User, string, time.Time, error) {
		return store.CreateEvalPrincipal(profile, ttl, maxActive)
	}, cfg)
}

// EvalTokenHandlerPG returns the HTTP handler for POST /api/eval/token backed by PostgresStore.
func EvalTokenHandlerPG(store *PostgresStore, cfg EvalTokenConfig) http.HandlerFunc {
	return newEvalTokenHandler(store.CreateEvalPrincipal, cfg)
}

func newEvalTokenHandler(create evalCreatorFunc, cfg EvalTokenConfig) http.HandlerFunc {
	if cfg.TokenTTL <= 0 {
		cfg.TokenTTL = 30 * time.Minute
	}
	if cfg.MaxActiveUsers <= 0 {
		cfg.MaxActiveUsers = 100
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeDomainError(w, domain.NewError(domain.ErrValidation, "method not allowed"))
			return
		}
		if !cfg.Enabled {
			writeDomainError(w, domain.NewError(domain.ErrForbidden, "eval token endpoint is disabled"))
			return
		}
		if cfg.AllowIP != nil && !cfg.AllowIP(clientIP(r)) {
			writeDomainError(w, domain.NewError(domain.ErrRateLimited, "too many eval token requests"))
			return
		}

		var req evalTokenRequest
		if r.Body != nil {
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&req); err != nil {
				writeDomainError(w, domain.NewError(domain.ErrValidation, "invalid eval token request body"))
				return
			}
		}

		diet := domain.DietVeg
		if strings.TrimSpace(req.Diet) != "" {
			parsed, ok := domain.ParseDiet(req.Diet)
			if !ok {
				writeDomainError(w, domain.NewError(domain.ErrValidation, "invalid diet value"))
				return
			}
			diet = parsed
		}

		mode := ApprovalModeExplicitApp
		if strings.TrimSpace(req.ApprovalMode) != "" {
			parsed, ok := domain.ParseApprovalMode(req.ApprovalMode)
			if !ok {
				writeDomainError(w, domain.NewError(domain.ErrValidation, "invalid approval_mode value"))
				return
			}
			mode = parsed
		}

		var budgetPaise *int64
		if req.BudgetINR != nil {
			const maxEvalBudgetINR int64 = 10_000_000 // INR 1 crore safety ceiling to prevent int64 overflow (AUD-012)
			if *req.BudgetINR < 0 || *req.BudgetINR > maxEvalBudgetINR {
				writeDomainError(w, domain.NewError(domain.ErrValidation, "budget_inr must be between 0 and 10000000"))
				return
			}
			bp := (*req.BudgetINR) * int64(domain.PaisePerINR)
			budgetPaise = &bp
		}

		user, rawToken, exp, err := create(r.Context(), domain.User{
			Diet:         diet,
			Allergens:    req.Allergens,
			City:         req.City,
			BudgetPaise:  budgetPaise,
			ApprovalMode: mode,
		}, cfg.TokenTTL, cfg.MaxActiveUsers)
		if err != nil {
			if de, ok := domain.AsDomainError(err); ok {
				writeDomainError(w, de)
				return
			}
			writeDomainError(w, domain.NewError(domain.ErrInternal, "failed to issue eval token"))
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(evalTokenResponse{
			Token:     rawToken,
			UserID:    user.ID,
			ExpiresAt: exp,
		})
	}
}

// BearerMiddleware enforces Authorization: Bearer <token> and injects Principal into context.
func BearerMiddleware(a Authenticator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hdr := r.Header.Get("Authorization")
			if hdr == "" || !strings.HasPrefix(hdr, "Bearer ") {
				w.Header().Set("WWW-Authenticate", `Bearer realm="twiggy"`)
				writeDomainError(w, domain.NewError(domain.ErrUnauthenticated, "missing bearer token"))
				return
			}
			raw := strings.TrimSpace(strings.TrimPrefix(hdr, "Bearer "))
			principal, err := a.Authenticate(r.Context(), raw)
			if err != nil {
				w.Header().Set("WWW-Authenticate", `Bearer realm="twiggy", error="invalid_token"`)
				if de, ok := domain.AsDomainError(err); ok {
					writeDomainError(w, de)
					return
				}
				writeDomainError(w, domain.NewError(domain.ErrUnauthenticated, "invalid bearer token"))
				return
			}
			next.ServeHTTP(w, r.WithContext(WithRawToken(WithPrincipal(r.Context(), principal), raw)))
		})
	}
}

func clientIP(r *http.Request) string {
	host := r.RemoteAddr
	if idx := strings.LastIndex(host, ":"); idx > 0 {
		return host[:idx]
	}
	return host
}

func writeDomainError(w http.ResponseWriter, err *domain.DomainError) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(err.HTTPStatus())
	_ = json.NewEncoder(w).Encode(err)
}
