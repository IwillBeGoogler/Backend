package application

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain/user"
)

// seedUsers behaves like the Postgres repo: usernames are unique case-insensitively
// and Ensure returns the existing row instead of failing.
type seedUsers struct{ *memUsers }

func (s seedUsers) GetByUsername(_ context.Context, n string) (user.User, error) {
	return s.find(func(u user.User) bool { return strings.EqualFold(u.Username, n) })
}
func (s seedUsers) Ensure(ctx context.Context, n, e string) (user.User, error) {
	if u, err := s.GetByUsername(ctx, n); err == nil {
		if u.Email == "" {
			u.Email = e
			s.byID[u.ID] = u
		}
		return u, nil
	}
	return s.Create(ctx, n, e)
}

// seedIdent records whether super_admin was assigned.
type seedIdent struct {
	*memIdentity
	roles      []string
	guardEmail string // email of the existing Guard account, "" if none
}

func (i *seedIdent) Roles(context.Context, int) ([]string, error) { return i.roles, nil }
func (i *seedIdent) AccountEmail(context.Context, int) (string, error) {
	return i.guardEmail, nil
}

func TestEnsureAdminRefusesForeignAccount(t *testing.T) {
	const pw = "S3cure-pass-77!"
	cases := []struct {
		name      string
		existing  *user.User
		roles     []string
		guardMail string
		username  string
		wantErr   bool
	}{
		{"fresh database", nil, nil, "", "root", false},
		{"squatted, other email", &user.User{ID: 5, Username: "root", Email: "evil@gmail.com"}, nil, "", "root", true},
		{"squatted, other letter case", &user.User{ID: 5, Username: "ROOT", Email: "evil@gmail.com"}, nil, "", "root", true},
		{"squatted, no email", &user.User{ID: 5, Username: "root"}, nil, "", "root", true},
		{"no email but already super admin", &user.User{ID: 5, Username: "root"}, []string{"super_admin"}, "", "root", false},
		{"matching restart", &user.User{ID: 5, Username: "root", Email: "Root@gmail.com"}, []string{"super_admin"}, "root@gmail.com", "root", false},
		{"matching, other username case", &user.User{ID: 5, Username: "ROOT", Email: "root@gmail.com"}, nil, "", "root", false},
		{"guard account has other email", &user.User{ID: 5, Username: "root", Email: "root@gmail.com"}, nil, "evil@gmail.com", "root", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mu := newMemUsers()
			if c.existing != nil {
				mu.byID[c.existing.ID] = *c.existing
			}
			id := &seedIdent{memIdentity: &memIdentity{}, roles: c.roles, guardEmail: c.guardMail}
			a, _ := accts(t, mu, id.memIdentity, memTokens{})
			a.identity, a.users = id, seedUsers{mu}
			err := a.EnsureAdmin(ctx, c.username, "root@gmail.com", pw)
			if c.wantErr {
				if !errors.Is(err, ErrAdminSeedRefused) {
					t.Fatalf("err = %v, want ErrAdminSeedRefused", err)
				}
				if id.ensured || len(mu.verified) != 0 {
					t.Errorf("refused seed still changed state: ensured=%v verified=%v", id.ensured, mu.verified)
				}
				return
			}
			if err != nil || !id.ensured {
				t.Fatalf("err = %v ensured = %v", err, id.ensured)
			}
		})
	}
}
