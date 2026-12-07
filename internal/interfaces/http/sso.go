package http

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/application"
)

// SocialProvider is one social login (Google, GitHub).
type SocialProvider interface {
	// Begin stores the flow bound to binding, the browser's secret (only its
	// SHA-256 is kept).
	Begin(ctx context.Context, binding string) (authURL string, err error)
	// Finish redeems the state exactly once and refuses, before exchanging
	// the code, unless binding is the one given to Begin.
	Finish(ctx context.Context, state, code, binding string) (application.ExternalIdentity, error)
}

// oauthCookieTTL matches the lifetime of the stored flow.
const oauthCookieTTL = 10 * time.Minute

// bindingCookie describes the cookie that ties an OAuth flow to the browser
// that started it, so a callback with someone else's state and code (login
// CSRF) is refused. Under https it is __Host- prefixed, which needs Path=/ and
// Secure; over plain http (dev) it is scoped to the callback path.
func (h *Handler) bindingCookie(provider string) http.Cookie {
	if strings.HasPrefix(strings.ToLower(h.PublicURL), "https://") {
		return http.Cookie{Name: "__Host-oauth_" + provider, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode}
	}
	return http.Cookie{Name: "oauth_" + provider, Path: "/api/auth/oauth/" + provider + "/callback", HttpOnly: true, SameSite: http.SameSiteLaxMode} //nolint:gosec // plain-http dev only: Secure would drop the cookie
}

func (h *Handler) socialProvider(w http.ResponseWriter, r *http.Request) (string, SocialProvider, bool) {
	name := r.PathValue("provider")
	p := h.Social[name]
	if p == nil {
		writeError(w, r, http.StatusNotFound, "social login is not enabled")
		return "", nil, false
	}
	return name, p, h.allow(w, r, "sso", 20, time.Minute)
}

// socialLogin sends the browser to the provider (google or github).
//
// Rate limit: 20 per minute per IP.
// Auth: none.
//
// spector:tags auth
func (h *Handler) socialLogin(w http.ResponseWriter, r *http.Request) {
	name, p, ok := h.socialProvider(w, r)
	if !ok {
		return
	}
	var raw [32]byte // 256 bits
	if _, err := rand.Read(raw[:]); err != nil {
		zap.L().Error("social binding", zap.Any("ctx", r.Context()), zap.Error(err))
		h.ssoRedirect(w, r, url.Values{"error": {"failed"}})
		return
	}
	binding := base64.RawURLEncoding.EncodeToString(raw[:])
	u, err := p.Begin(r.Context(), binding)
	if err != nil {
		zap.L().Error("social begin", zap.Any("ctx", r.Context()), zap.String("provider", name), zap.Error(err))
		h.Accounts.RecordSSOFailure(r.Context(), name, "begin", h.meta(r))
		h.ssoRedirect(w, r, url.Values{"error": {"failed"}})
		return
	}
	c := h.bindingCookie(name) //nolint:gosec // Secure under https, see bindingCookie
	c.Value, c.MaxAge = binding, int(oauthCookieTTL/time.Second)
	http.SetCookie(w, &c)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, u, http.StatusFound)
}

// socialCallback finishes the sign-in and redirects to the client with the
// session token, an mfa_token or an error code in the URL fragment, never the query.
//
// Rate limit: 20 per minute per IP.
// Auth: none.
//
// spector:tags auth
func (h *Handler) socialCallback(w http.ResponseWriter, r *http.Request) {
	name, p, ok := h.socialProvider(w, r)
	if !ok {
		return
	}
	ctx, m, q := r.Context(), h.meta(r), r.URL.Query()
	// The binding cookie is single use: clear it whatever happens next.
	c := h.bindingCookie(name) //nolint:gosec // Secure under https, see bindingCookie
	binding := ""
	if bc, err := r.Cookie(c.Name); err == nil {
		binding = bc.Value
	}
	c.MaxAge = -1
	http.SetCookie(w, &c)
	fail := func(code, reason string, err error) {
		if err != nil {
			zap.L().Warn("social sign-in", zap.Any("ctx", ctx), zap.String("provider", name), zap.String("reason", reason), zap.Error(err))
		}
		h.Accounts.RecordSSOFailure(ctx, name, reason, m)
		h.ssoRedirect(w, r, url.Values{"error": {code}})
	}
	if q.Get("error") != "" {
		fail("failed", "provider_error", nil)
		return
	}
	id, err := p.Finish(ctx, q.Get("state"), q.Get("code"), binding)
	if err != nil {
		fail("failed", "rejected", err)
		return
	}
	s, err := h.Accounts.LoginExternal(ctx, name, id, m)
	var se *application.SSOError
	switch {
	case errors.As(err, &se):
		fail(se.Code, se.Code, nil)
		return
	case err != nil:
		fail("failed", "login", err)
		return
	}
	if s.MFARequired { // the account has two-factor: the client continues at /api/auth/login-2fa
		h.ssoRedirect(w, r, url.Values{"mfa_token": {s.MFAToken}})
		return
	}
	// A top-level navigation cannot send X-Refresh-Transport, so the refresh
	// token always travels as the cookie and never in the fragment.
	if s.RefreshToken != "" {
		h.setRefreshCookie(w, s.RefreshToken, s.RefreshExpiresAt)
	}
	h.ssoRedirect(w, r, url.Values{"access_token": {s.AccessToken}, "token": {s.AccessToken},
		"expires_at":         {s.ExpiresAt.UTC().Format(time.RFC3339)},
		"refresh_expires_at": {s.RefreshExpiresAt.UTC().Format(time.RFC3339)}})
}

// ssoRedirect sends the browser to SITE_URL/auth/callback#<values>.
func (h *Handler) ssoRedirect(w http.ResponseWriter, r *http.Request, v url.Values) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.Redirect(w, r, trimSlash(h.SiteURL)+"/auth/callback#"+v.Encode(), http.StatusFound)
}

func trimSlash(s string) string {
	for len(s) > 0 && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}
