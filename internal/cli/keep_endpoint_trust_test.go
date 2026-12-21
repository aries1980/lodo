package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestKeepEndpointOverridesRejectedWithoutTrust(t *testing.T) {
	const master = "fake-master-secret"
	var mu sync.Mutex
	var hits int
	var bodySeen []string
	srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		hits++
		bodySeen = append(bodySeen, string(body))
		mu.Unlock()
		if r.URL.Path == "/auth" {
			_, _ = w.Write([]byte("Auth=fake-oauth-token\nExpiry=3600\n"))
			return
		}
		_, _ = w.Write([]byte(`{"toVersion":"v1","nodes":[]}`))
	}))
	srv.Start()
	hitCount := func() int {
		mu.Lock()
		defer mu.Unlock()
		return hits
	}
	sawSecret := func() bool {
		mu.Lock()
		defer mu.Unlock()
		for _, body := range bodySeen {
			if strings.Contains(body, master) {
				return true
			}
		}
		return false
	}

	cases := []struct {
		name   string
		config string
		env    bool
	}{
		{
			name: "config endpoints",
			config: "\nkeep:\n  sync_url: " + srv.URL +
				"\n  auth_url: " + srv.URL + "/auth" +
				"\n  sources:\n    - name: personal-keep\n      backend: keep-personal\n      email: me@gmail.com\n",
		},
		{
			name:   "env endpoints",
			config: "\nkeep:\n  sources:\n    - name: personal-keep\n      backend: keep-personal\n      email: me@gmail.com\n",
			env:    true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mu.Lock()
			hits = 0
			bodySeen = nil
			mu.Unlock()
			t.Setenv("LODO_KEEP_TRUSTED_ORIGINS", "")
			t.Setenv("LODO_KEEP_TOKEN_PERSONAL_KEEP", master)
			if tc.env {
				t.Setenv("LODO_KEEP_SYNC_URL", srv.URL)
				t.Setenv("LODO_KEEP_AUTH_URL", srv.URL+"/auth")
			} else {
				t.Setenv("LODO_KEEP_SYNC_URL", "")
				t.Setenv("LODO_KEEP_AUTH_URL", "")
			}

			e := mustE2E(t, e2eOptions{Google: true, ConfigExtra: tc.config})
			code, out, errOut := e.Run("forecast")
			if code == 0 {
				t.Fatalf("forecast with untrusted Keep endpoint succeeded: out=%q stderr=%q", out, errOut)
			}
			if !strings.Contains(errOut, "trusted") || !strings.Contains(errOut, "keep.trusted_origins") {
				t.Fatalf("stderr = %q, want trusted origin guidance", errOut)
			}
			if hitCount() != 0 || sawSecret() {
				t.Fatalf("untrusted endpoint received %d request(s), master token seen=%v", hitCount(), sawSecret())
			}
			if strings.Contains(out+errOut, master) {
				t.Fatalf("command output leaked the fake master token: out=%q stderr=%q", out, errOut)
			}
		})
	}
}
