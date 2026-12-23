package auth

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/workos/workos-go/v11"

	"github.com/kirankumar-varri/twiggy/internal/domain"
)

const (
	authKitPKCECookie    = "twiggy_authkit_pkce"
	authKitPKCECookieTTL = 10 * time.Minute
	maxAuthKitCookieLen  = 1024
)

// AuthKitConfig configures the WorkOS AuthKit hosted sign-in flow.
type AuthKitConfig struct {
	APIKey      string
	ClientID    string
	RedirectURI string
}

// AuthKitHandlers serves /auth/login, /auth/callback and /auth/logout for WorkOS AuthKit.
// The callback exchanges the code (PKCE + state bound to a short-lived cookie) and returns a Twiggy session.
type AuthKitHandlers struct {
	client      *workos.Client
	redirectURI string
	secure      bool
	store       ExternalAuthStore
	allowIP     func(string) bool
}

// NewAuthKitHandlers constructs AuthKit handlers. When the config is incomplete, handlers respond 503.
func NewAuthKitHandlers(cfg AuthKitConfig, store ExternalAuthStore, allowIP func(string) bool) *AuthKitHandlers {
	h := &AuthKitHandlers{store: store, allowIP: allowIP}
	apiKey := strings.TrimSpace(cfg.APIKey)
	clientID := strings.TrimSpace(cfg.ClientID)
	redirectURI := strings.TrimSpace(cfg.RedirectURI)
	if apiKey == "" || clientID == "" || redirectURI == "" {
		return h
	}
	h.client = workos.NewClient(apiKey, workos.WithClientID(clientID))
	h.redirectURI = redirectURI
	if u, err := url.Parse(redirectURI); err == nil {
		h.secure = u.Scheme == "https"
	}
	return h
}

// Enabled reports whether AuthKit is fully configured.
func (h *AuthKitHandlers) Enabled() bool {
	return h != nil && h.client != nil && h.store != nil
}

// CallbackPath returns the path component of the configured redirect URI.
func (h *AuthKitHandlers) CallbackPath() string {
	if h == nil || h.redirectURI == "" {
		return ""
	}
	u, err := url.Parse(h.redirectURI)
	if err != nil {
		return ""
	}
	return u.Path
}

type authKitPKCEState struct {
	State        string `json:"s"`
	CodeVerifier string `json:"v"`
}

// Login handles GET /auth/login by redirecting to the AuthKit hosted sign-in page.
// This is also the WorkOS "Initiate login URI" and must remain public.
func (h *AuthKitHandlers) Login(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeDomainError(w, domain.NewError(domain.ErrValidation, "method not allowed"))
		return
	}
	if !h.Enabled() {
		writeAuthKitUnavailable(w)
		return
	}
	if h.allowIP != nil && !h.allowIP(clientIP(r)) {
		writeDomainError(w, domain.NewError(domain.ErrRateLimited, "too many sign-in attempts"))
		return
	}

	provider := "authkit"
	params := workos.AuthKitAuthorizationURLParams{
		RedirectURI: h.redirectURI,
		Provider:    &provider,
	}
	if hint := strings.TrimSpace(r.URL.Query().Get("screen_hint")); hint == "sign-up" || hint == "sign-in" {
		params.ScreenHint = &hint
	}
	result, err := h.client.GetAuthKitPKCEAuthorizationURL(params)
	if err != nil {
		writeDomainError(w, domain.NewError(domain.ErrInternal, "failed to start sign-in"))
		return
	}

	raw, err := json.Marshal(authKitPKCEState{State: result.State, CodeVerifier: result.CodeVerifier})
	if err != nil {
		writeDomainError(w, domain.NewError(domain.ErrInternal, "failed to start sign-in"))
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     authKitPKCECookie,
		Value:    base64.RawURLEncoding.EncodeToString(raw),
		Path:     "/",
		MaxAge:   int(authKitPKCECookieTTL / time.Second),
		HttpOnly: true,
		Secure:   h.secure,
		SameSite: http.SameSiteLaxMode,
	})
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, result.URL, http.StatusFound)
}

// Callback handles GET on the redirect URI: verifies state, exchanges the code with WorkOS,
// and returns a Twiggy session payload (same shape as /api/auth/google).
func (h *AuthKitHandlers) Callback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeDomainError(w, domain.NewError(domain.ErrValidation, "method not allowed"))
		return
	}
	if !h.Enabled() {
		writeAuthKitUnavailable(w)
		return
	}
	if h.allowIP != nil && !h.allowIP(clientIP(r)) {
		writeDomainError(w, domain.NewError(domain.ErrRateLimited, "too many sign-in attempts"))
		return
	}
	w.Header().Set("Cache-Control", "no-store")

	saved, ok := h.readPKCECookie(r)
	h.clearPKCECookie(w)

	q := r.URL.Query()
	if q.Get("error") != "" {
		writeDomainError(w, domain.NewError(domain.ErrUnauthenticated, "sign-in was not completed"))
		return
	}
	code := strings.TrimSpace(q.Get("code"))
	state := q.Get("state")
	if code == "" {
		writeDomainError(w, domain.NewError(domain.ErrValidation, "code is required"))
		return
	}
	if !ok || state == "" || subtle.ConstantTimeCompare([]byte(state), []byte(saved.State)) != 1 {
		writeDomainError(w, domain.NewError(domain.ErrUnauthenticated, "invalid or expired sign-in state"))
		return
	}

	params := &workos.UserManagementAuthenticateWithCodeParams{
		Code:         code,
		CodeVerifier: &saved.CodeVerifier,
	}
	if ip := clientIP(r); ip != "" {
		params.IPAddress = &ip
	}
	if ua := r.UserAgent(); ua != "" {
		params.UserAgent = &ua
	}
	resp, err := h.client.UserManagement().AuthenticateWithCode(r.Context(), params)
	if err != nil || resp == nil || resp.User == nil {
		writeDomainError(w, domain.NewError(domain.ErrUnauthenticated, "sign-in failed"))
		return
	}
	user := resp.User
	if !user.EmailVerified {
		writeDomainError(w, domain.NewError(domain.ErrForbidden, "verified email is required"))
		return
	}

	payload, err := h.store.SignInExternal(r.Context(), "workos", user.ID, user.Email, authKitDisplayName(user), q.Get("city"))
	if err != nil {
		if de, ok := domain.AsDomainError(err); ok {
			writeDomainError(w, de)
			return
		}
		writeDomainError(w, domain.NewError(domain.ErrInternal, "sign-in failed"))
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(payload)
}

// Logout handles /auth/logout by clearing any in-flight AuthKit state and redirecting home.
// Twiggy bearer sessions are held by the client and must be discarded there.
func (h *AuthKitHandlers) Logout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		writeDomainError(w, domain.NewError(domain.ErrValidation, "method not allowed"))
		return
	}
	h.clearPKCECookie(w)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, "/", http.StatusFound)
}

func (h *AuthKitHandlers) readPKCECookie(r *http.Request) (authKitPKCEState, bool) {
	c, err := r.Cookie(authKitPKCECookie)
	if err != nil || c.Value == "" || len(c.Value) > maxAuthKitCookieLen {
		return authKitPKCEState{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil {
		return authKitPKCEState{}, false
	}
	var st authKitPKCEState
	if err := json.Unmarshal(raw, &st); err != nil || st.State == "" || st.CodeVerifier == "" {
		return authKitPKCEState{}, false
	}
	return st, true
}

func (h *AuthKitHandlers) clearPKCECookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     authKitPKCECookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h != nil && h.secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func authKitDisplayName(u *workos.User) string {
	if u.Name != nil && strings.TrimSpace(*u.Name) != "" {
		return strings.TrimSpace(*u.Name)
	}
	var parts []string
	if u.FirstName != nil && strings.TrimSpace(*u.FirstName) != "" {
		parts = append(parts, strings.TrimSpace(*u.FirstName))
	}
	if u.LastName != nil && strings.TrimSpace(*u.LastName) != "" {
		parts = append(parts, strings.TrimSpace(*u.LastName))
	}
	return strings.Join(parts, " ")
}

func writeAuthKitUnavailable(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusServiceUnavailable)
	_ = json.NewEncoder(w).Encode(domain.NewError(domain.ErrForbidden, "workos sign-in is not configured"))
}
