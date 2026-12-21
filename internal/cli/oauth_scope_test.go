package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/oauth2"

	"github.com/aries1980/lodo/internal/gauth"
)

func TestAuthGoogleKeepScopeOptIn(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{
			name: "default calendar scopes only",
			want: []string{gauth.Scope, gauth.CalendarMetaScope},
		},
		{
			name: "keep scope flag opts in",
			args: []string{"--keep-scope"},
			want: []string{gauth.Scope, gauth.CalendarMetaScope, gauth.KeepScope},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("XDG_STATE_HOME", dir)
			credPath := filepath.Join(dir, "lodo", "credentials.json")
			if err := os.MkdirAll(filepath.Dir(credPath), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(credPath,
				[]byte(`{"logseq":{"token":"st-token"},"google":{"client_id":"cid","client_secret":"secret"}}`), 0o600); err != nil {
				t.Fatal(err)
			}

			exchanges := 0
			srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := r.ParseForm(); err != nil {
					t.Errorf("ParseForm: %v", err)
				}
				exchanges++
				if r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("code") != "auth-code" {
					t.Errorf("exchange = %v, want authorization_code for auth-code", r.Form)
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token": "1//access", "refresh_token": "1//granted", "expires_in": 3600, "token_type": "Bearer",
				})
			}))
			srv.Start()
			oldEndpoint := googleEndpoint
			googleEndpoint = oauth2.Endpoint{
				AuthURL:   srv.URL + "/authorize",
				TokenURL:  srv.URL + "/token",
				AuthStyle: oauth2.AuthStyleInParams,
			}
			t.Cleanup(func() { googleEndpoint = oldEndpoint })

			lines := &bytes.Buffer{}
			runFeed := stdin
			stdin = func() io.Reader { return lines }
			t.Cleanup(func() { stdin = runFeed })

			var raised []url.Values
			out := callbackFeeder(t, lines, &raised)
			stderr := &strings.Builder{}
			args := append([]string{"auth", "google", "--no-launch-browser"}, tt.args...)
			code := Run(args, out, stderr)
			if code != 0 {
				t.Fatalf("auth google: exit %d, stderr %q", code, stderr.String())
			}
			if exchanges != 1 {
				t.Fatalf("token exchanges = %d, want 1", exchanges)
			}
			if len(raised) != 1 {
				t.Fatalf("raised authorization URLs = %d, want 1", len(raised))
			}
			got := strings.Fields(raised[0].Get("scope"))
			if !slices.Equal(got, tt.want) {
				t.Fatalf("scopes = %q, want exactly %q", got, tt.want)
			}
		})
	}
}

func callbackFeeder(t *testing.T, lines *bytes.Buffer, raised *[]url.Values) io.Writer {
	t.Helper()
	return writeFunc(func(p []byte) (int, error) {
		for line := range strings.SplitSeq(string(p), "\n") {
			trimmed := strings.TrimSpace(line)
			if !strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
				continue
			}
			u, err := url.Parse(trimmed)
			if err != nil {
				t.Errorf("parse raised URL %q: %v", trimmed, err)
				continue
			}
			q := u.Query()
			if q.Get("state") == "" {
				continue
			}
			*raised = append(*raised, q)
			_, port, err := net.SplitHostPort(strings.TrimPrefix(q.Get("redirect_uri"), "http://"))
			if err != nil {
				t.Errorf("redirect_uri %q: %v", q.Get("redirect_uri"), err)
				continue
			}
			fmt.Fprintf(lines, "http://127.0.0.1:%s/?code=auth-code&state=%s\n",
				port, url.QueryEscape(q.Get("state")))
		}
		return len(p), nil
	})
}
