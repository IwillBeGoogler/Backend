package application

import (
	"context"
	"errors"
	"testing"
)

// countingIdent counts the sessions opened.
type countingIdent struct {
	*c2Ident
	started int
}

func (i *countingIdent) StartSession(ctx context.Context, id int, m Meta) (Credentials, error) {
	i.started++
	return i.c2Ident.StartSession(ctx, id, m)
}

// A social sign-in must not skip the second factor the password login asks for.
func TestLoginExternalTwoFactor(t *testing.T) {
	id := ExternalIdentity{Subject: "sub", Email: "ali@x.io", EmailVerified: true}
	cases := []struct {
		name        string
		mfaOn       bool
		issueErr    error
		wantSession bool
		wantErr     error
	}{
		{"mfa off: session as before", false, nil, true, nil},
		{"mfa on: challenge, no session", true, nil, false, nil},
		{"mfa on, challenge store fails: no session", true, errC2, false, errC2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newC2()
			ident := &countingIdent{c2Ident: e.id}
			e.a.identity = ident
			e.a.Social = &c2Social{uid: 1} // already linked to ali (id 1)
			if c.mfaOn {
				e.enable("S")
			}
			e.a.Challenges = c2Challenges{issueErr: c.issueErr}
			s, err := e.a.LoginExternal(ctx, "google", id, Meta{IP: "1.1.1.1"})
			if !errors.Is(err, c.wantErr) {
				t.Fatalf("err = %v, want %v", err, c.wantErr)
			}
			if c.wantSession {
				if s.MFARequired || s.AccessToken == "" || ident.started != 1 {
					t.Fatalf("session = %+v started = %d", s, ident.started)
				}
				return
			}
			if ident.started != 0 || s.AccessToken != "" || s.Token != "" {
				t.Fatalf("session opened without second factor: %+v started = %d", s, ident.started)
			}
			if c.wantErr == nil && (!s.MFARequired || s.MFAToken != "chal") {
				t.Fatalf("challenge = %+v", s)
			}
		})
	}
}

// The token LoginExternal issues is the one LoginMFA redeems, with its attempt limits.
func TestLoginExternalChallengeRedeemsAtLoginMFA(t *testing.T) {
	e := newC2()
	e.a.Social = &c2Social{uid: 1}
	e.enable("S")
	s, err := e.a.LoginExternal(ctx, "google", ExternalIdentity{Subject: "sub", Email: "ali@x.io", EmailVerified: true}, Meta{})
	if err != nil || !s.MFARequired {
		t.Fatalf("%+v %v", s, err)
	}
	if _, err := e.a.Challenges.Attempt(ctx, s.MFAToken); err != nil {
		t.Fatalf("challenge not accepted by Attempt: %v", err)
	}
}
