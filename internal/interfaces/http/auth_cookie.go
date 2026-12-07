package http

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/application"
	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain"
)

// Tokens: login and refresh answer {access_token, expires_at, refresh_token,
// refresh_expires_at}. The client keeps both and sends the access token as
// Authorization: Bearer, the refresh token to POST /api/auth/refresh.

// A browser client that reaches the API same-origin opts in to keeping the
// refresh token in an HttpOnly cookie by sending this header with login,
// login-2fa, register, refresh and logout. Without it every endpoint behaves
// as before (token in the body, the cookie is neither read nor set), so
// script-readable legacy mode never hands out a cookie's token.
const refreshTransportHeader = "X-Refresh-Transport"

func cookieTransport(r *http.Request) bool {
	return strings.EqualFold(strings.TrimSpace(r.Header.Get(refreshTransportHeader)), "cookie")
}

// refreshCookiePath keeps the cookie off every route but the auth ones.
const refreshCookiePath = "/api/auth"

// refreshCookie describes the refresh token cookie. Under https it is
// __Secure- prefixed and Secure; over plain http (dev) it is plain. Same rule
// as bindingCookie (PublicURL). Guard's own cookies are guard_session and
// guard_refresh, so the names never collide.
func (h *Handler) refreshCookie() http.Cookie {
	c := http.Cookie{Name: "refresh", Path: refreshCookiePath, HttpOnly: true, SameSite: http.SameSiteStrictMode} //nolint:gosec // Secure set below under https; plain-http dev only
	if strings.HasPrefix(strings.ToLower(h.PublicURL), "https://") {
		c.Name, c.Secure = "__Secure-refresh", true
	}
	return c
}

// setRefreshCookie stores token until expires (the refresh token's own expiry).
func (h *Handler) setRefreshCookie(w http.ResponseWriter, token string, expires time.Time) {
	c := h.refreshCookie() //nolint:gosec // Secure under https, see refreshCookie
	c.Value = token
	if c.MaxAge = int(time.Until(expires).Seconds()); c.MaxAge <= 0 {
		return // already expired: setting it would delete it
	}
	http.SetCookie(w, &c)
}

func (h *Handler) clearRefreshCookie(w http.ResponseWriter) {
	c := h.refreshCookie() //nolint:gosec // Secure under https, see refreshCookie
	c.MaxAge = -1
	http.SetCookie(w, &c)
}

// cookieRefreshToken is the refresh token the browser sent as a cookie.
func (h *Handler) cookieRefreshToken(r *http.Request) string {
	if c, err := r.Cookie(h.refreshCookie().Name); err == nil {
		return c.Value
	}
	return ""
}

// respondSession answers with a session (access and refresh token). In
// cookie transport the refresh token goes to the cookie, not the body.
func (h *Handler) respondSession(w http.ResponseWriter, r *http.Request, status int, s application.Session, err error) {
	if err == nil {
		w.Header().Set("Cache-Control", "no-store")
		if cookieTransport(r) {
			if s.RefreshToken != "" {
				h.setRefreshCookie(w, s.RefreshToken, s.RefreshExpiresAt)
			}
			s.RefreshToken = ""
		}
	}
	respond(w, r, status, s, err, "")
}

type refreshInput struct {
	RefreshToken string `json:"refresh_token"`
}

// refreshToken reads the refresh token from the JSON body {"refresh_token"}
// or Authorization: Bearer <refresh token> (an access token there is not a
// refresh token and is ignored).
func refreshToken(r *http.Request) string {
	if r.Body != nil && r.ContentLength != 0 {
		var in refreshInput
		if json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<10)).Decode(&in) == nil && in.RefreshToken != "" {
			return in.RefreshToken
		}
	}
	if b := bearer(r); b != "" && !looksLikeJWT(b) {
		return b
	}
	return ""
}

func looksLikeJWT(s string) bool { return strings.HasPrefix(s, "eyJ") && strings.Count(s, ".") == 2 }

func unauthorized(err error) bool { return errors.Is(err, domain.ErrUnauthorized) }
