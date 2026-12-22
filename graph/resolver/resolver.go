package resolver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/kirankumar-varri/twiggy/graph/generated"
	"github.com/kirankumar-varri/twiggy/internal/auth"
	"github.com/kirankumar-varri/twiggy/internal/commerce"
	"github.com/kirankumar-varri/twiggy/internal/domain"
	twiggygql "github.com/kirankumar-varri/twiggy/internal/graphql"
)

// AuthAPI abstracts authentication and credential operations for GraphQL resolvers.
type AuthAPI interface {
	RegisterUser(ctx context.Context, email, password, name, city string) (auth.SessionPayload, error)
	SignIn(ctx context.Context, email, password string) (auth.SessionPayload, error)
	RefreshSession(ctx context.Context, refreshToken string) (auth.SessionPayload, error)
	RevokeRawToken(ctx context.Context, rawToken string) error
	CreatePAT(ctx context.Context, userID, name string, scopes []string) (auth.TokenMeta, string, error)
	ListPATs(ctx context.Context, userID string) ([]auth.TokenMeta, error)
	RevokeToken(ctx context.Context, userID, tokenID string) error
	SetUserApprovalMode(ctx context.Context, userID string, mode auth.ApprovalMode) error
}

// CommerceAPI abstracts single-source commerce operations for GraphQL resolvers.
// Both *commerce.Engine and *commerce.PostgresStore satisfy this interface.
type CommerceAPI interface {
	commerce.Service
	ApproveOrder(ctx context.Context, p auth.Principal, confirmationID, channel string, acknowledgeHighValue bool) (domain.OrderPreview, error)
	UpdateCartItem(ctx context.Context, p auth.Principal, dishID string, quantity int) (domain.Cart, error)
	ClearCart(ctx context.Context, p auth.Principal) (domain.Cart, error)
	ListOrders(ctx context.Context, p auth.Principal, limit int) ([]domain.Order, error)
	GetUser(ctx context.Context, p auth.Principal) (domain.User, error)
	UpdateProfile(ctx context.Context, p auth.Principal, in commerce.UpdateProfileInput) (domain.User, error)
	ListAddresses(ctx context.Context, p auth.Principal) ([]domain.Address, error)
	UpsertAddress(ctx context.Context, p auth.Principal, addr domain.Address) (domain.Address, error)
	DeleteAddress(ctx context.Context, p auth.Principal, id string) error
	GetRestaurant(ctx context.Context, id string) (domain.Restaurant, error)
}

// Resolver wires thin GraphQL resolvers to CommerceAPI and AuthAPI.
type Resolver struct {
	Commerce CommerceAPI
	Auth     AuthAPI
}

// NewResolver constructs a Resolver injected with commerce and auth backends.
func NewResolver(c CommerceAPI, a AuthAPI) *Resolver {
	return &Resolver{Commerce: c, Auth: a}
}

// MemoryAuthAdapter wraps *auth.MemoryStore to satisfy AuthAPI.
type MemoryAuthAdapter struct {
	Store *auth.MemoryStore
}

func (m MemoryAuthAdapter) RegisterUser(_ context.Context, email, password, name, city string) (auth.SessionPayload, error) {
	return m.Store.RegisterUser(email, password, name, city)
}

func (m MemoryAuthAdapter) SignIn(_ context.Context, email, password string) (auth.SessionPayload, error) {
	return m.Store.SignIn(email, password)
}

func (m MemoryAuthAdapter) RefreshSession(_ context.Context, refreshToken string) (auth.SessionPayload, error) {
	return m.Store.RefreshSession(refreshToken)
}

func (m MemoryAuthAdapter) RevokeRawToken(_ context.Context, rawToken string) error {
	return m.Store.RevokeRawToken(rawToken)
}

// DefaultPATTTL bounds personal access tokens issued through GraphQL (90 days).
const DefaultPATTTL = 90 * 24 * time.Hour

func (m MemoryAuthAdapter) CreatePAT(_ context.Context, userID, name string, scopes []string) (auth.TokenMeta, string, error) {
	return m.Store.CreatePAT(userID, name, scopes, DefaultPATTTL)
}

func (m MemoryAuthAdapter) ListPATs(_ context.Context, userID string) ([]auth.TokenMeta, error) {
	return m.Store.ListPATs(userID), nil
}

func (m MemoryAuthAdapter) RevokeToken(_ context.Context, userID, tokenID string) error {
	return m.Store.RevokeToken(userID, tokenID)
}

func (m MemoryAuthAdapter) SetUserApprovalMode(_ context.Context, userID string, mode auth.ApprovalMode) error {
	return m.Store.SetUserApprovalMode(userID, mode)
}

// PostgresAuthAdapter wraps *auth.PostgresStore to satisfy AuthAPI.
type PostgresAuthAdapter struct {
	Store *auth.PostgresStore
}

func (p PostgresAuthAdapter) RegisterUser(ctx context.Context, email, password, name, city string) (auth.SessionPayload, error) {
	return p.Store.RegisterUser(ctx, email, password, name, city)
}

func (p PostgresAuthAdapter) SignIn(ctx context.Context, email, password string) (auth.SessionPayload, error) {
	return p.Store.SignIn(ctx, email, password)
}

func (p PostgresAuthAdapter) RefreshSession(ctx context.Context, refreshToken string) (auth.SessionPayload, error) {
	return p.Store.RefreshSession(ctx, refreshToken)
}

func (p PostgresAuthAdapter) RevokeRawToken(ctx context.Context, rawToken string) error {
	return p.Store.RevokeRawToken(ctx, rawToken)
}

func (p PostgresAuthAdapter) CreatePAT(ctx context.Context, userID, name string, scopes []string) (auth.TokenMeta, string, error) {
	return p.Store.CreatePAT(ctx, userID, name, scopes, DefaultPATTTL)
}

func (p PostgresAuthAdapter) ListPATs(ctx context.Context, userID string) ([]auth.TokenMeta, error) {
	return p.Store.ListPATs(ctx, userID)
}

func (p PostgresAuthAdapter) RevokeToken(ctx context.Context, userID, tokenID string) error {
	return p.Store.RevokeToken(ctx, userID, tokenID)
}

func (p PostgresAuthAdapter) SetUserApprovalMode(ctx context.Context, userID string, mode auth.ApprovalMode) error {
	return p.Store.SetUserApprovalMode(ctx, userID, mode)
}

// Directives returns the generated DirectiveRoot enforcing @auth on protected fields.
func Directives() generated.DirectiveRoot {
	return generated.DirectiveRoot{
		Auth: func(ctx context.Context, _ any, next graphql.Resolver) (any, error) {
			p, ok := auth.PrincipalFromContext(ctx)
			if !ok || p.UserID == "" {
				return nil, domain.NewError(domain.ErrUnauthenticated, "authentication required")
			}
			return next(ctx)
		},
	}
}

// NewHandler constructs a gqlgen HTTP handler guarded by query depth/complexity/limit checks,
// @auth enforcement, and masked error presentation.
func NewHandler(c CommerceAPI, a AuthAPI, guardCfg twiggygql.GuardConfig) http.Handler {
	es := generated.NewExecutableSchema(generated.Config{
		Resolvers:  NewResolver(c, a),
		Directives: Directives(),
	})

	srv := handler.New(es)
	srv.AddTransport(transport.POST{})
	srv.SetErrorPresenter(func(ctx context.Context, err error) *gqlerror.Error {
		var target error = err
		if unwrapped := errors.Unwrap(err); unwrapped != nil {
			if _, ok := domain.AsDomainError(unwrapped); ok {
				target = unwrapped
			}
		}
		masked := twiggygql.MaskError(target)
		gqlErr := graphql.DefaultErrorPresenter(ctx, err)
		gqlErr.Message = masked.Message
		if gqlErr.Extensions == nil {
			gqlErr.Extensions = make(map[string]any)
		}
		gqlErr.Extensions["code"] = string(masked.Code)
		gqlErr.Extensions["suggestion"] = masked.Suggestion
		gqlErr.Extensions["retryable"] = masked.Retryable
		return gqlErr
	})

	return queryGuardMiddleware(guardCfg, srv)
}

// NewExecutableHandler wraps NewHandler with optional bearer authentication extraction so public
// mutations (signUp, signIn, refreshSession) work without a token while @auth fields reject missing/invalid tokens.
func NewExecutableHandler(c CommerceAPI, a AuthAPI, authenticator auth.Authenticator, guardCfg twiggygql.GuardConfig) http.Handler {
	inner := NewHandler(c, a, guardCfg)
	if authenticator == nil {
		return inner
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hdr := r.Header.Get("Authorization"); len(hdr) > 7 && strings.EqualFold(hdr[:7], "Bearer ") {
			raw := strings.TrimSpace(hdr[7:])
			if p, err := authenticator.Authenticate(r.Context(), raw); err == nil {
				ctx := auth.WithRawToken(auth.WithPrincipal(r.Context(), p), raw)
				r = r.WithContext(ctx)
			}
		}
		inner.ServeHTTP(w, r)
	})
}

func queryGuardMiddleware(cfg twiggygql.GuardConfig, next http.Handler) http.Handler {
	if cfg.MaxBodyBytes <= 0 {
		cfg.MaxBodyBytes = twiggygql.DefaultMaxBodyBytes
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			next.ServeHTTP(w, r)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, int64(cfg.MaxBodyBytes)+1))
		if err != nil {
			writeGraphQLDomainError(w, domain.NewError(domain.ErrValidation, "failed to read request body"))
			return
		}
		if len(body) > cfg.MaxBodyBytes {
			writeGraphQLDomainError(w, domain.NewError(domain.ErrValidation, "query exceeds maximum allowed body size"))
			return
		}
		var req struct {
			Query string `json:"query"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			writeGraphQLDomainError(w, domain.NewError(domain.ErrValidation, "invalid GraphQL request JSON"))
			return
		}
		if _, err := twiggygql.ValidateQuery(req.Query, cfg); err != nil {
			if de, ok := domain.AsDomainError(err); ok {
				writeGraphQLDomainError(w, de)
				return
			}
			writeGraphQLDomainError(w, domain.NewError(domain.ErrValidation, "invalid GraphQL query"))
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		next.ServeHTTP(w, r)
	})
}

func writeGraphQLDomainError(w http.ResponseWriter, de *domain.DomainError) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(de.HTTPStatus())
	_ = json.NewEncoder(w).Encode(map[string]any{
		"errors": []map[string]any{
			{
				"message": de.Message,
				"extensions": map[string]any{
					"code":       string(de.Code),
					"suggestion": de.Suggestion,
					"retryable":  de.Retryable,
				},
			},
		},
	})
}
