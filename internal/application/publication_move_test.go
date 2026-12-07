package application

import (
	"context"
	"errors"
	"testing"

	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain"
	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain/post"
	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain/publication"
	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain/user"
)

// pubRoles keeps roles per publication: roles[publicationID][userID].
type pubRoles struct {
	publication.Repository
	roles map[int]map[int]publication.Role
}

func (r pubRoles) Role(_ context.Context, pubID, uid int) (publication.Role, error) {
	return r.roles[pubID][uid], nil
}

// movePosts records the publication a post was saved with.
type movePosts struct{ *fatPosts }

func (m movePosts) Update(_ context.Context, id int, d post.Draft) (post.Post, error) {
	p := m.posts[id]
	p.Title, p.PublicationID = d.Title, d.PublicationID
	m.posts[id] = p
	return p, nil
}

// An editor of the post's publication may edit the post but must not move it:
// the publication a post belongs to is the author's choice.
func TestUpdatePostEditorCannotMovePost(t *testing.T) {
	const author, editor = 7, 2
	setup := func(caller int) *fatWorld {
		w := newFat(caller)
		w.b.Publications = pubRoles{roles: map[int]map[int]publication.Role{
			1: {editor: publication.RoleEditor, author: publication.RoleWriter},
			2: {editor: publication.RoleOwner, author: publication.RoleWriter},
		}}
		p := pub(1, author)
		p.PublicationID = 1
		w.p.posts[1] = p
		w.b.Posts = movePosts{w.p}
		return w
	}
	ed := user.User{ID: editor, Username: "vali"}

	for _, target := range []int{2, 0} {
		w := setup(editor)
		if _, err := w.b.UpdatePost(ctx, ed, 1, post.Draft{Title: "t", Body: "b", PublicationID: target}); !errors.Is(err, domain.ErrForbidden) {
			t.Errorf("editor moved the post to publication %d: %v", target, err)
		}
		if got := w.p.posts[1].PublicationID; got != 1 {
			t.Errorf("post publication = %d, want 1", got)
		}
	}

	// The editor still edits the post in place.
	w := setup(editor)
	if _, err := w.b.UpdatePost(ctx, ed, 1, post.Draft{Title: "edited", Body: "b", PublicationID: 1}); err != nil {
		t.Errorf("editor editing in place: %v", err)
	}

	// The author moves their own post where they may write.
	w = setup(author)
	if _, err := w.b.UpdatePost(ctx, user.User{ID: author, Username: "sam"}, 1, post.Draft{Title: "t", Body: "b", PublicationID: 2}); err != nil {
		t.Errorf("author moving own post: %v", err)
	}
	if got := w.p.posts[1].PublicationID; got != 2 {
		t.Errorf("post publication = %d, want 2", got)
	}
}
