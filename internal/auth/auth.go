package auth

import (
	"context"

	"github.com/kirankumar-varri/twiggy/internal/domain"
)

// PrincipalKind distinguishes end users from automated evaluation callers.
type PrincipalKind = domain.PrincipalKind

const (
	PrincipalUser PrincipalKind = domain.PrincipalKindUser
	PrincipalEval PrincipalKind = domain.PrincipalKindEval
)

// ApprovalMode controls whether order confirmation requires explicit app/runtime approval.
type ApprovalMode = domain.ApprovalMode

const (
	ApprovalModeExplicitApp   ApprovalMode = domain.ApprovalModeExplicitApp
	ApprovalModePreviewIDOnly ApprovalMode = domain.ApprovalModePreviewIDOnly
)

// Canonical OAuth/PAT/eval scopes (ADR 0003 D4).
const (
	ScopeCatalogRead  = "catalog:read"
	ScopeCartWrite    = "cart:write"
	ScopeOrderPreview = "order:preview"
	ScopeOrderPlace   = "order:place"
	ScopeOrderRead    = "order:read"
	ScopeOrderCancel  = "order:cancel"
)

// DefaultUserScopes grants standard commerce operations to authenticated principals.
var DefaultUserScopes = []string{
	ScopeCatalogRead,
	ScopeCartWrite,
	ScopeOrderPreview,
	ScopeOrderPlace,
	ScopeOrderRead,
	ScopeOrderCancel,
}

// Principal represents the verified caller injected into request context.
type Principal struct {
	UserID       string        `json:"user_id"`
	Kind         PrincipalKind `json:"kind"`
	Scopes       []string      `json:"scopes"`
	ApprovalMode ApprovalMode  `json:"approval_mode"`
}

// HasScope reports whether the principal carries the given scope.
func (p Principal) HasScope(scope string) bool {
	for _, s := range p.Scopes {
		if s == scope {
			return true
		}
	}
	return false
}

// Authenticator verifies an opaque bearer credential and returns a Principal.
type Authenticator interface {
	Authenticate(ctx context.Context, rawToken string) (Principal, error)
}

type principalCtxKey struct{}
type rawTokenCtxKey struct{}

// WithPrincipal attaches a verified Principal to ctx.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalCtxKey{}, p)
}

// PrincipalFromContext retrieves the verified Principal from ctx.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	if ctx == nil {
		return Principal{}, false
	}
	p, ok := ctx.Value(principalCtxKey{}).(Principal)
	return p, ok
}

// WithRawToken attaches the caller's raw bearer token to ctx (used strictly by signOut revocation).
func WithRawToken(ctx context.Context, rawToken string) context.Context {
	return context.WithValue(ctx, rawTokenCtxKey{}, rawToken)
}

// RawTokenFromContext retrieves the caller's raw bearer token from ctx.
func RawTokenFromContext(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	t, ok := ctx.Value(rawTokenCtxKey{}).(string)
	return t, ok && t != ""
}
