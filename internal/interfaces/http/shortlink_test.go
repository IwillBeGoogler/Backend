package http

import (
	"context"
	"net/http"
	"testing"

	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain"
	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain/post"
)

type shortPosts struct{ richPosts }

func (f *shortPosts) GetByShortCode(_ context.Context, code string) (post.Post, error) {
	switch code {
	case "aB3dE":
		return post.Post{ID: 1, Slug: "hello-1234", Author: "alice", Status: post.StatusPublished}, nil
	case "Dr4ft":
		return post.Post{ID: 2, Slug: "draft-1234", Author: "alice", Status: post.StatusDraft}, nil
	}
	return post.Post{}, domain.ErrNotFound
}

func TestShortLinkRedirect(t *testing.T) {
	g := newRichRig(t, nil)
	// swap in the fake that knows codes
	g.h.Blog.Posts = &shortPosts{richPosts{zPosts{g.c}}}
	w := g.do(http.MethodGet, "/s/aB3dE", "", 0)
	if w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != "/@alice/hello-1234" {
		t.Fatalf("got %d %q", w.Code, w.Header().Get("Location"))
	}
	for _, code := range []string{"zzzzz", "Dr4ft", "toolong1", "a-b_c"} {
		if w := g.do(http.MethodGet, "/s/"+code, "", 0); w.Code != http.StatusNotFound {
			t.Errorf("/s/%s: %d, want 404", code, w.Code)
		}
	}
}
