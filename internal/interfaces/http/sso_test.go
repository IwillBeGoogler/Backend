package http

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/application"
	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain/mfa"
)

// bindProv behaves like the real providers' contract: Begin stores the hash of the
// browser binding, Finish consumes the state and only "exchanges" on a match.
type bindProv struct {
	stored    string
	used      bool
	exchanges int
}

func (p *bindProv) Begin(_ context.Context, binding string) (string, error) {
	sum := sha256.Sum256([]byte(binding))
	p.stored, p.used = hex.EncodeToString(sum[:]), false
	return "https://idp.example/authorize?state=s1", nil
}

func (p *bindProv) Finish(_ context.Context, state, code, binding string) (application.ExternalIdentity, error) {
	if p.used || state != "s1" {
		return application.ExternalIdentity{}, errors.New("unknown state")
	}
	p.used = true
	sum := sha256.Sum256([]byte(binding))
	if binding == "" || subtle.ConstantTimeCompare([]byte(p.stored), []byte(hex.EncodeToString(sum[:]))) != 1 {
		return application.ExternalIdentity{}, errors.New("state not bound to this browser")
	}
	p.exchanges++
	return application.ExternalIdentity{Subject: "s1", Email: "a@b.co", EmailVerified: true, Name: "A"}, nil
}

type mfaOn struct{ *zMFA }

func (m mfaOn) Get(context.Context, int) (mfa.State, error) {
	now := time.Now()
	return mfa.State{Secret: "x", EnabledAt: &now}, nil
}

type tokChal struct{ *zChal }

func (tokChal) Issue(context.Context, int, time.Duration) (string, error) { return "chal-token", nil }

func ssoRig(t *testing.T, publicURL string) (*blogRig, *bindProv) {
	t.Helper()
	g := newBlogRig(t)
	p := &bindProv{}
	g.h.Social = map[string]SocialProvider{"github": p}
	g.h.PublicURL = publicURL
	return g, p
}

func setCookie(w *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func fragment(t *testing.T, w *httptest.ResponseRecorder) url.Values {
	t.Helper()
	loc, err := url.Parse(w.Header().Get("Location"))
	if err != nil || w.Code != http.StatusFound || loc.Path != "/auth/callback" {
		t.Fatalf("redirect = %d %q", w.Code, w.Header().Get("Location"))
	}
	f, err := url.ParseQuery(loc.Fragment)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

const cbURL = "/api/auth/oauth/github/callback?state=s1&code=c"

func TestSocialLoginSetsBindingCookie(t *testing.T) {
	cases := []struct {
		name, publicURL, cookie, path string
		secure                        bool
	}{
		{"https", "https://api.example", "__Host-oauth_github", "/", true},
		{"http dev", "http://localhost:8080", "oauth_github", "/api/auth/oauth/github/callback", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g, p := ssoRig(t, c.publicURL)
			w := g.do("GET", "/api/auth/oauth/github/login", "", 0)
			ck := setCookie(w, c.cookie)
			if w.Code != http.StatusFound || ck == nil {
				t.Fatalf("login = %d, cookie %q missing in %v", w.Code, c.cookie, w.Result().Header["Set-Cookie"])
			}
			if !ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode || ck.Secure != c.secure || ck.Path != c.path || ck.MaxAge != 600 {
				t.Errorf("cookie attrs = %+v", ck)
			}
			// 256 random bits, base64url: 43 chars; the flow stores only its hash.
			if len(ck.Value) != 43 {
				t.Errorf("value %q is not 256 bits", ck.Value)
			}
			sum := sha256.Sum256([]byte(ck.Value))
			if p.stored != hex.EncodeToString(sum[:]) {
				t.Error("flow state does not hold the SHA-256 of the cookie")
			}
		})
	}
}

func TestSocialCallbackBinding(t *testing.T) {
	const cookie = "oauth_github"
	login := func(g *blogRig) string {
		return setCookie(g.do("GET", "/api/auth/oauth/github/login", "", 0), cookie).Value
	}
	cases := []struct {
		name    string
		cookie  func(real string) string // "" sends none
		wantErr bool
	}{
		{"matching cookie", func(r string) string { return r }, false},
		{"no cookie", func(string) string { return "" }, true},
		{"wrong cookie", func(string) string { return "attacker-value" }, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g, p := ssoRig(t, "http://localhost:8080")
			real := login(g)
			var hdr []string
			if v := c.cookie(real); v != "" {
				hdr = []string{"Cookie", cookie + "=" + v}
			}
			w := g.do("GET", cbURL, "", 0, hdr...)
			f := fragment(t, w)
			if c.wantErr {
				if f.Get("error") != "failed" || f.Get("access_token") != "" || p.exchanges != 0 {
					t.Fatalf("fragment %v exchanges %d", f, p.exchanges)
				}
			} else if f.Get("error") != "" || !f.Has("access_token") || f.Has("mfa_token") || p.exchanges != 1 {
				t.Fatalf("fragment %v exchanges %d", f, p.exchanges)
			}
			// cleared in every outcome
			if ck := setCookie(w, cookie); ck == nil || ck.MaxAge >= 0 {
				t.Errorf("binding cookie not cleared: %+v", ck)
			}
			// state is single use, even with the right cookie
			w = g.do("GET", cbURL, "", 0, "Cookie", cookie+"="+real)
			if f := fragment(t, w); f.Get("error") != "failed" || p.exchanges > 1 {
				t.Errorf("replay: %v exchanges %d", f, p.exchanges)
			}
		})
	}
}

func TestSocialCallbackClearsHostCookieAndProviderError(t *testing.T) {
	g, _ := ssoRig(t, "https://api.example")
	w := g.do("GET", "/api/auth/oauth/github/callback?error=access_denied", "", 0)
	ck := setCookie(w, "__Host-oauth_github")
	if ck == nil || ck.MaxAge >= 0 || ck.Path != "/" || !ck.Secure {
		t.Fatalf("cookie = %+v", ck)
	}
	if f := fragment(t, w); f.Get("error") != "failed" {
		t.Fatal(f)
	}
}

// With two-factor on, the callback hands the client a challenge, not a session.
func TestSocialCallbackTwoFactorFragment(t *testing.T) {
	g, _ := ssoRig(t, "http://localhost:8080")
	g.h.Accounts.MFA = mfaOn{&zMFA{g.c}}
	g.h.Accounts.Challenges = tokChal{&zChal{g.c}}
	real := setCookie(g.do("GET", "/api/auth/oauth/github/login", "", 0), "oauth_github").Value
	w := g.do("GET", cbURL, "", 0, "Cookie", "oauth_github="+real)
	f := fragment(t, w)
	if f.Get("mfa_token") != "chal-token" {
		t.Fatalf("fragment = %v", f)
	}
	for _, k := range []string{"access_token", "token", "refresh_token", "expires_at", "error"} {
		if f.Has(k) {
			t.Errorf("fragment carries %q: %v", k, f)
		}
	}
	if !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Error("callback must not be cached")
	}
}
