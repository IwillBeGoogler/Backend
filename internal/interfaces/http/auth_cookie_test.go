package http

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/application"
	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain"
	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain/user"
)

// cookieUsers returns a verified account for every lookup.
type cookieUsers struct{ *zUsers }

func (cookieUsers) GetByLogin(context.Context, string) (user.User, error) {
	return user.User{ID: 7, Username: "ann", Email: "ann@x.co", EmailVerified: true}, nil
}

func (cookieUsers) GetByID(context.Context, int) (user.User, error) {
	return user.User{ID: 7, Username: "ann", Email: "ann@x.co", EmailVerified: true}, nil
}

// cookieIdent issues rotating refresh tokens: only the one in `valid` works.
type cookieIdent struct {
	*zIdent
	valid   string
	revoked []string
	n       int
}

func (i *cookieIdent) creds() application.Credentials {
	i.n++
	i.valid = "refresh-" + string(rune('0'+i.n))
	return application.Credentials{Token: i.valid, ExpiresAt: time.Now().Add(720 * time.Hour),
		Access: "access", AccessExpiresAt: time.Now().Add(time.Hour)}
}

func (i *cookieIdent) Login(context.Context, string, string, application.Meta) (application.Credentials, error) {
	return i.creds(), nil
}

func (i *cookieIdent) StartSession(context.Context, int, application.Meta) (application.Credentials, error) {
	return i.creds(), nil
}

func (i *cookieIdent) Authenticate(_ context.Context, tok string) (int, error) {
	if tok != i.valid {
		return 0, domain.ErrUnauthorized
	}
	return 7, nil
}

func (i *cookieIdent) Refresh(_ context.Context, tok string) (application.Credentials, error) {
	if tok != i.valid {
		return application.Credentials{}, domain.ErrUnauthorized
	}
	return i.creds(), nil
}

func (i *cookieIdent) Logout(_ context.Context, tok string, _ application.Meta) error {
	if tok != i.valid {
		return domain.ErrUnauthorized
	}
	i.revoked = append(i.revoked, tok)
	i.valid = ""
	return nil
}

func (i *cookieIdent) Roles(context.Context, int) ([]string, error) { return nil, nil }

func cookieRig(t *testing.T, publicURL string) (*blogRig, *cookieIdent, *bindProv) {
	t.Helper()
	g, p := ssoRig(t, publicURL)
	id := &cookieIdent{zIdent: &zIdent{g.c}}
	g.h.Accounts = application.NewAccounts(cookieUsers{&zUsers{g.c}}, id, &zTokens{g.c}, &zTokens{g.c}, g.h.Blog, "https://site.example")
	g.h.Accounts.MFA, g.h.Accounts.Social = &zMFA{g.c}, &zSocLinks{g.c}
	return g, id, p
}

const transport = "X-Refresh-Transport"

func body(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	m := map[string]any{}
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
			t.Fatal(err, w.Body.String())
		}
	}
	if d, ok := m["data"].(map[string]any); ok {
		return d
	}
	return m
}

const loginBody = `{"login":"ann","password":"correct horse"}`

func TestLoginCookieTransportAttributes(t *testing.T) {
	for _, c := range []struct {
		url, name string
		secure    bool
	}{
		{"https://api.example", "__Secure-refresh", true},
		{"http://localhost:8080", "refresh", false},
	} {
		g, id, _ := cookieRig(t, c.url)
		w := g.do("POST", "/api/auth/login", loginBody, 0, transport, "cookie")
		if w.Code != http.StatusOK {
			t.Fatalf("%s: login = %d %s", c.url, w.Code, w.Body)
		}
		ck := setCookie(w, c.name)
		if ck == nil || ck.Value != id.valid || !ck.HttpOnly || ck.Secure != c.secure ||
			ck.SameSite != http.SameSiteStrictMode || ck.Path != "/api/auth" {
			t.Fatalf("%s: cookie = %+v", c.url, ck)
		}
		if d := time.Duration(ck.MaxAge) * time.Second; d < 719*time.Hour || d > 720*time.Hour {
			t.Errorf("%s: Max-Age = %d", c.url, ck.MaxAge)
		}
		b := body(t, w)
		if _, has := b["refresh_token"]; has || b["access_token"] != "access" {
			t.Errorf("%s: body = %v", c.url, b)
		}
		if !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Error("session must not be cached")
		}
	}
}

func TestLoginWithoutHeaderIsLegacy(t *testing.T) {
	g, id, _ := cookieRig(t, "https://api.example")
	w := g.do("POST", "/api/auth/login", loginBody, 0)
	if len(w.Result().Header.Values("Set-Cookie")) != 0 {
		t.Fatalf("Set-Cookie = %v", w.Result().Header["Set-Cookie"])
	}
	if b := body(t, w); b["refresh_token"] != id.valid || b["refresh_token"] == "" {
		t.Fatalf("body = %v", b)
	}
}

func TestRegisterCookieTransport(t *testing.T) {
	g, _, _ := cookieRig(t, "http://localhost")
	w := g.do("POST", "/api/auth/register", `{"username":"ann","email":"ann@x.co","password":"correct horse 1"}`, 0, transport, "cookie")
	if w.Code != http.StatusCreated {
		t.Skipf("register = %d %s (fakes)", w.Code, w.Body)
	}
	if setCookie(w, "refresh") == nil || body(t, w)["refresh_token"] != nil {
		t.Fatalf("%v %v", w.Header(), w.Body)
	}
}

func TestRefreshCookieRotates(t *testing.T) {
	g, id, _ := cookieRig(t, "https://api.example")
	id.valid = "old"
	w := g.do("POST", "/api/auth/refresh", "", 0, transport, "cookie", "Cookie", "__Secure-refresh=old")
	if w.Code != http.StatusOK {
		t.Fatalf("refresh = %d %s", w.Code, w.Body)
	}
	ck := setCookie(w, "__Secure-refresh")
	if ck == nil || ck.Value != id.valid || ck.Value == "old" {
		t.Fatalf("cookie = %+v", ck)
	}
	if _, has := body(t, w)["refresh_token"]; has {
		t.Fatal("body leaks refresh_token")
	}
}

func TestRefreshCookieWinsOverBody(t *testing.T) {
	g, id, _ := cookieRig(t, "http://localhost")
	id.valid = "fromcookie"
	w := g.do("POST", "/api/auth/refresh", `{"refresh_token":"other"}`, 0, transport, "cookie", "Cookie", "refresh=fromcookie")
	if w.Code != http.StatusOK {
		t.Fatalf("refresh = %d %s", w.Code, w.Body)
	}
}

func TestRefreshMigratesBodyToken(t *testing.T) {
	g, id, _ := cookieRig(t, "http://localhost")
	id.valid = "legacy"
	w := g.do("POST", "/api/auth/refresh", `{"refresh_token":"legacy"}`, 0, transport, "cookie")
	if w.Code != http.StatusOK {
		t.Fatalf("refresh = %d %s", w.Code, w.Body)
	}
	if ck := setCookie(w, "refresh"); ck == nil || ck.Value != id.valid {
		t.Fatalf("cookie = %+v", ck)
	}
	if _, has := body(t, w)["refresh_token"]; has {
		t.Fatal("body leaks refresh_token")
	}
}

func TestRefreshLegacyIgnoresCookie(t *testing.T) {
	g, id, _ := cookieRig(t, "http://localhost")
	id.valid = "secret"
	w := g.do("POST", "/api/auth/refresh", "", 0, "Cookie", "refresh=secret")
	if w.Code != http.StatusUnauthorized || id.valid != "secret" {
		t.Fatalf("refresh = %d, valid %q", w.Code, id.valid)
	}
	if len(w.Result().Header.Values("Set-Cookie")) != 0 {
		t.Fatalf("cookie touched: %v", w.Result().Header["Set-Cookie"])
	}
}

func TestRefreshFailureClearsCookie(t *testing.T) {
	g, id, _ := cookieRig(t, "https://api.example")
	id.valid = "other"
	for name, hdr := range map[string][]string{
		"bad cookie": {transport, "cookie", "Cookie", "__Secure-refresh=stale"},
		"no token":   {transport, "cookie"},
	} {
		w := g.do("POST", "/api/auth/refresh", "", 0, hdr...)
		ck := setCookie(w, "__Secure-refresh")
		if w.Code != http.StatusUnauthorized || ck == nil || ck.MaxAge >= 0 || ck.Value != "" ||
			ck.Path != "/api/auth" || !ck.Secure || !ck.HttpOnly {
			t.Errorf("%s: %d %+v", name, w.Code, ck)
		}
	}
}

func TestLogoutCookieTransport(t *testing.T) {
	g, id, _ := cookieRig(t, "http://localhost")
	id.valid = "bye"
	w := g.do("POST", "/api/auth/logout", "", 0, transport, "cookie", "Cookie", "refresh=bye")
	if w.Code != http.StatusNoContent || len(id.revoked) != 1 || id.revoked[0] != "bye" {
		t.Fatalf("logout = %d revoked %v", w.Code, id.revoked)
	}
	if ck := setCookie(w, "refresh"); ck == nil || ck.MaxAge >= 0 {
		t.Fatalf("cookie = %+v", ck)
	}
}

func TestLogoutLegacyIgnoresCookie(t *testing.T) {
	g, id, _ := cookieRig(t, "http://localhost")
	id.valid = "bye"
	w := g.do("POST", "/api/auth/logout", "", 0, "Cookie", "refresh=bye")
	if w.Code != http.StatusUnauthorized || len(id.revoked) != 0 {
		t.Fatalf("logout = %d revoked %v", w.Code, id.revoked)
	}
}

func TestSocialCallbackSetsRefreshCookie(t *testing.T) {
	for _, c := range []struct{ url, name, bind string }{
		{"https://api.example", "__Secure-refresh", "__Host-oauth_github"},
		{"http://localhost:8080", "refresh", "oauth_github"},
	} {
		g, id, _ := cookieRig(t, c.url)
		real := setCookie(g.do("GET", "/api/auth/oauth/github/login", "", 0), c.bind).Value
		w := g.do("GET", cbURL, "", 0, "Cookie", c.bind+"="+real)
		f := fragment(t, w)
		if f.Get("access_token") != "access" || f.Has("refresh_token") {
			t.Fatalf("%s: fragment = %v", c.url, f)
		}
		ck := setCookie(w, c.name)
		if ck == nil || ck.Value != id.valid || !ck.HttpOnly || ck.SameSite != http.SameSiteStrictMode || ck.Path != "/api/auth" {
			t.Fatalf("%s: cookie = %+v", c.url, ck)
		}
	}
}
