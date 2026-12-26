package httpx

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/domain"
)

// expoHostingOriginRE matches HTTPS Expo Hosting production and preview URLs
// (e.g. https://twiggy-genie.expo.app, https://twiggy-genie--preview.expo.app).
// Strictly anchors scheme and host with valid DNS labels only (no ports, paths, or lookalikes).
var expoHostingOriginRE = regexp.MustCompile(`^https://[a-z0-9-]+(\.[a-z0-9-]+)*\.expo\.app$`)

// IsAllowedOrigin reports whether origin matches the explicit allowlist or an HTTPS *.expo.app origin.
func IsAllowedOrigin(origin string, allow map[string]bool) bool {
	norm := strings.ToLower(strings.TrimSpace(origin))
	if norm == "" {
		return false
	}
	if allow[norm] {
		return true
	}
	return expoHostingOriginRE.MatchString(norm)
}

type reqIDCtxKey struct{}

// RequestIDFromContext returns the correlation request ID attached to ctx.
func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(reqIDCtxKey{}).(string)
	return id
}

// RequestID attaches an X-Request-Id header and context value.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.Header.Get("X-Request-Id"))
		if id == "" || len(id) > 64 {
			b := make([]byte, 8)
			_, _ = rand.Read(b)
			id = hex.EncodeToString(b)
		}
		w.Header().Set("X-Request-Id", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), reqIDCtxKey{}, id)))
	})
}

// Recover catches panics and returns a masked 500 JSON error without stack traces.
func Recover(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					if logger != nil {
						logger.Error("http panic recovered",
							"request_id", RequestIDFromContext(r.Context()),
							"method", r.Method,
							"path", r.URL.Path,
						)
					}
					writeError(w, domain.NewError(domain.ErrInternal, "internal server error"))
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// SecurityHeaders applies baseline API hardening headers.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

// BodyLimit caps incoming HTTP request body size.
func BodyLimit(maxBytes int64) func(http.Handler) http.Handler {
	if maxBytes <= 0 {
		maxBytes = 64 * 1024
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.ContentLength > maxBytes {
				writeError(w, domain.NewError(domain.ErrValidation, "request body exceeds maximum allowed size"))
				return
			}
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
			}
			next.ServeHTTP(w, r)
		})
	}
}

// CORS enforces an explicit Origin allowlist plus HTTPS *.expo.app origins.
func CORS(allowedOrigins []string) func(http.Handler) http.Handler {
	allow := toLowerSet(allowedOrigins)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := strings.TrimSpace(r.Header.Get("Origin"))
			allowed := origin != "" && IsAllowedOrigin(origin, allow)
			if allowed {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Set("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Accept, X-Request-Id, Mcp-Session-Id, MCP-Protocol-Version")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Expose-Headers", "Mcp-Session-Id, WWW-Authenticate")
			}
			if r.Method == http.MethodOptions {
				if origin != "" && !allowed {
					writeError(w, domain.NewError(domain.ErrForbidden, "origin not allowed"))
					return
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// OriginHostGuard validates Host and Origin headers to mitigate DNS rebinding and CSRF.
func OriginHostGuard(allowedHosts, allowedOrigins []string) func(http.Handler) http.Handler {
	hostSet := toLowerSet(allowedHosts)
	originSet := toLowerSet(allowedOrigins)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			host := stripPort(r.Host)
			if len(hostSet) > 0 && host != "" && !hostSet[strings.ToLower(host)] {
				writeError(w, domain.NewError(domain.ErrForbidden, "host not allowed"))
				return
			}
			origin := strings.TrimSpace(r.Header.Get("Origin"))
			if origin != "" && !IsAllowedOrigin(origin, originSet) {
				writeError(w, domain.NewError(domain.ErrForbidden, "origin not allowed"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RateLimiter implements a sliding-window counter per key.
type RateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	now     func() time.Time
	buckets map[string][]time.Time
}

// NewRateLimiter creates a limiter allowing limit requests per window per key.
func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	if limit <= 0 {
		limit = 60
	}
	if window <= 0 {
		window = time.Minute
	}
	return &RateLimiter{
		limit:   limit,
		window:  window,
		now:     time.Now,
		buckets: make(map[string][]time.Time),
	}
}

// Allow reports whether key may proceed and records the hit if allowed.
func (rl *RateLimiter) Allow(key string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := rl.now()
	cutoff := now.Add(-rl.window)
	hits := rl.buckets[key]
	kept := hits[:0]
	for _, ts := range hits {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= rl.limit {
		rl.buckets[key] = kept
		return false
	}
	rl.buckets[key] = append(kept, now)
	return true
}

// Middleware rate-limits requests by IP and (when present) SHA-256 hash of bearer token.
func (rl *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := stripPort(r.RemoteAddr)
		if !rl.Allow("ip:" + ip) {
			w.Header().Set("Retry-After", "60")
			writeError(w, domain.NewError(domain.ErrRateLimited, "rate limit exceeded"))
			return
		}
		if hdr := r.Header.Get("Authorization"); strings.HasPrefix(hdr, "Bearer ") {
			sum := sha256.Sum256([]byte(strings.TrimPrefix(hdr, "Bearer ")))
			tokKey := "tok:" + hex.EncodeToString(sum[:8])
			if !rl.Allow(tokKey) {
				w.Header().Set("Retry-After", "60")
				writeError(w, domain.NewError(domain.ErrRateLimited, "token rate limit exceeded"))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// Healthz returns HTTP 200 when the process is alive.
func Healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

// Readyz returns HTTP 200 when readyFn returns true, else 503.
func Readyz(readyFn func() bool) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if readyFn != nil && !readyFn() {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"status":"not_ready"}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ready"}`))
	}
}

// Chain applies middleware left-to-right around h.
func Chain(h http.Handler, mws ...func(http.Handler) http.Handler) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}

func stripPort(hostport string) string {
	host, _, err := net.SplitHostPort(hostport)
	if err == nil {
		return host
	}
	return hostport
}

func toLowerSet(items []string) map[string]bool {
	set := make(map[string]bool, len(items))
	for _, item := range items {
		t := strings.ToLower(strings.TrimSpace(item))
		if t != "" {
			set[t] = true
		}
	}
	return set
}

func writeError(w http.ResponseWriter, err *domain.DomainError) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(err.HTTPStatus())
	_ = json.NewEncoder(w).Encode(err)
}
