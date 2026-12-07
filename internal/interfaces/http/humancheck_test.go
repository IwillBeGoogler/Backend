package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/infrastructure/captcha"
)

func TestHumanCheckOutcomes(t *testing.T) {
	down := func(context.Context, string, string) error { return errors.New("turnstile: connection refused") }
	cases := []struct {
		name     string
		captcha  func(context.Context, string, string) error
		failOpen bool
		ok       bool
		status   int
	}{
		{"not configured", nil, false, true, http.StatusOK},
		{"valid token", func(context.Context, string, string) error { return nil }, false, true, http.StatusOK},
		{"invalid token", func(context.Context, string, string) error { return captcha.ErrFailed }, false, false, http.StatusBadRequest},
		{"invalid token ignores fail-open", func(context.Context, string, string) error { return captcha.ErrFailed }, true, false, http.StatusBadRequest},
		{"provider down fails closed", down, false, false, http.StatusServiceUnavailable},
		{"provider down with fail-open", down, true, true, http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := NewHandler(Deps{Captcha: tc.captcha, CaptchaFailOpen: tc.failOpen})
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPost, "/api/auth/register", nil)
			if got := h.humanCheck(w, r, "tok", ""); got != tc.ok {
				t.Fatalf("humanCheck = %v, want %v", got, tc.ok)
			}
			if w.Code != tc.status {
				t.Fatalf("status = %d, want %d", w.Code, tc.status)
			}
			if tc.status == http.StatusServiceUnavailable && !strings.Contains(w.Body.String(), "try again") {
				t.Errorf("body lacks retry hint: %s", w.Body)
			}
		})
	}
}
