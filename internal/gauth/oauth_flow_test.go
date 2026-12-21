package gauth_test

import (
	"bytes"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/aries1980/lodo/internal/gauth"
)

func TestAuthScopes(t *testing.T) {
	tests := []struct {
		name      string
		keepScope bool
		want      []string
	}{
		{
			name: "calendar and calendar metadata by default",
			want: []string{gauth.Scope, gauth.CalendarMetaScope},
		},
		{
			name:      "workspace keep scope is opt-in",
			keepScope: true,
			want:      []string{gauth.Scope, gauth.CalendarMetaScope, gauth.KeepScope},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &tokenExchanges{}
			c := &capture{t: t}
			lines := &bytes.Buffer{}
			in := pasteInputs(t, s, c, lines, func(state, port string) string {
				return pastedAddress(state, port)
			})
			in.KeepScope = tt.keepScope
			if _, err := gauth.Run(t.Context(), in); err != nil {
				t.Fatalf("Run: %v", err)
			}
			got := strings.Fields(c.query().Get("scope"))
			if !slices.Equal(got, tt.want) {
				t.Fatalf("scopes = %q, want exactly %q", got, tt.want)
			}
			if len(s.code) != 1 {
				t.Fatalf("code exchanges = %d, want 1", len(s.code))
			}
		})
	}
}

func TestInvalidCallbacksNeverExchange(t *testing.T) {
	tests := []struct {
		name        string
		callback    func(state, port string) string
		wantErr     string
		forbidError string
	}{
		{
			name: "missing state success",
			callback: func(_, port string) string {
				return fmt.Sprintf("http://127.0.0.1:%s/?code=auth-code\n", port)
			},
			wantErr: "state",
		},
		{
			name: "empty state success",
			callback: func(_, port string) string {
				return fmt.Sprintf("http://127.0.0.1:%s/?code=auth-code&state=\n", port)
			},
			wantErr: "state",
		},
		{
			name: "wrong state success",
			callback: func(_, port string) string {
				return fmt.Sprintf("http://127.0.0.1:%s/?code=auth-code&state=stale-state\n", port)
			},
			wantErr: "state",
		},
		{
			name: "duplicate state success",
			callback: func(state, port string) string {
				return fmt.Sprintf("http://127.0.0.1:%s/?code=auth-code&state=%s&state=other\n", port, url.QueryEscape(state))
			},
			wantErr: "state",
		},
		{
			name: "missing state error callback",
			callback: func(_, port string) string {
				return fmt.Sprintf("http://127.0.0.1:%s/?error=access_denied\n", port)
			},
			wantErr:     "state",
			forbidError: "access_denied",
		},
		{
			name: "wrong state error callback",
			callback: func(_, port string) string {
				return fmt.Sprintf("http://127.0.0.1:%s/?error=access_denied&state=stale-state\n", port)
			},
			wantErr:     "state",
			forbidError: "access_denied",
		},
		{
			name: "matching state error callback",
			callback: func(state, port string) string {
				return fmt.Sprintf("http://127.0.0.1:%s/?error=access_denied&state=%s\n", port, url.QueryEscape(state))
			},
			wantErr: "access_denied",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &tokenExchanges{}
			c := &capture{t: t}
			lines := &bytes.Buffer{}
			_, err := gauth.Run(t.Context(), pasteInputs(t, s, c, lines, tt.callback))
			if err == nil {
				t.Fatal("Run accepted an invalid callback URL")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Run err = %v, want %q", err, tt.wantErr)
			}
			if tt.forbidError != "" && strings.Contains(err.Error(), tt.forbidError) {
				t.Fatalf("Run err = %v used the callback error field before checking state", err)
			}
			if len(s.code) != 0 {
				t.Fatalf("code exchanges = %d, want zero", len(s.code))
			}
		})
	}
}

func TestLoopbackErrorCallbackRequiresExactState(t *testing.T) {
	s := &tokenExchanges{}
	c := &capture{t: t}
	_, err := gauth.Run(t.Context(), gauth.Inputs{
		Client:   credsPair(),
		Endpoint: s.endpoint(t),
		Raise:    c.raise(fireRedirect("error=access_denied&state=from-a-different-run")),
	})
	if err == nil || !strings.Contains(err.Error(), "state") {
		t.Fatalf("Run err = %v, want a state mismatch", err)
	}
	if strings.Contains(err.Error(), "access_denied") {
		t.Fatalf("Run err = %v used the callback error field before checking state", err)
	}
	if len(s.code) != 0 {
		t.Fatalf("code exchanges = %d, want zero", len(s.code))
	}
}

func TestBareCodePKCEStillWorks(t *testing.T) {
	s := &tokenExchanges{}
	c := &capture{t: t}
	var lines bytes.Buffer
	in := pasteInputs(t, s, c, &lines, func(_, _ string) string {
		return "auth-code\n"
	})
	res, err := gauth.Run(t.Context(), in)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.RefreshToken != "1//stored-refresh-token" {
		t.Fatalf("RefreshToken = %q", res.RefreshToken)
	}
	if len(s.code) != 1 {
		t.Fatalf("code exchanges = %d, want 1", len(s.code))
	}
	form := s.code[0]
	if form.Get("code") != "auth-code" {
		t.Fatalf("exchange code = %q, want auth-code", form.Get("code"))
	}
	if form.Get("code_verifier") == "" {
		t.Fatal("bare-code exchange omitted the PKCE verifier")
	}
	pkceHolds(t, c.query(), form)
}
