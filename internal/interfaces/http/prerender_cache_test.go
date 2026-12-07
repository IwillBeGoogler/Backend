package http

import (
	"net/http"
	"testing"
)

// A signed-in viewer may be shown content others cannot see (their own draft),
// so a shared cache must never store that response.
func TestPrerenderNotPubliclyCachedForSignedInViewer(t *testing.T) {
	g := newRichRig(t, nil)
	if got := g.do(http.MethodGet, "/api/prerender/p/abc", "", 0).Header().Get("Cache-Control"); got != "public, max-age=300" {
		t.Errorf("anonymous Cache-Control = %q", got)
	}
	w := g.do(http.MethodGet, "/api/prerender/p/abc", "", 1)
	if got := w.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Errorf("signed-in Cache-Control = %q", got)
	}
	if got := w.Header().Get("Vary"); got != "Authorization, Cookie" {
		t.Errorf("signed-in Vary = %q", got)
	}
}
