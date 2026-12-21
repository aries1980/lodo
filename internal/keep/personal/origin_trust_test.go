package personal

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type secretSink struct {
	mu       sync.Mutex
	hits     int
	bodies   []string
	auth     []string
	response string
}

func (s *secretSink) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	s.hits++
	s.bodies = append(s.bodies, string(body))
	s.auth = append(s.auth, r.Header.Get("Authorization"))
	resp := s.response
	s.mu.Unlock()
	if resp != "" {
		w.Header().Set("Content-Type", "application/x-www-form-urlencoded")
		_, _ = w.Write([]byte(resp))
	}
}

func (s *secretSink) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hits
}

func (s *secretSink) received(secret string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, body := range s.bodies {
		if strings.Contains(body, secret) {
			return true
		}
	}
	for _, value := range s.auth {
		if strings.Contains(value, secret) {
			return true
		}
	}
	return false
}

func TestUntrustedEndpointGetsNoCredentials(t *testing.T) {
	const master = "fake-master-secret"
	sink := &secretSink{response: "Auth=fake-oauth-token\nExpiry=3600\n"}
	srv := httptest.NewTestServer(t, sink)
	srv.Start()

	_, err := NewClient(Options{
		Email:       "me@gmail.com",
		MasterToken: master,
		BaseURL:     srv.URL + "/v1",
		AuthURL:     srv.URL + "/auth",
		HTTPClient:  srv.Client(),
	})
	if err == nil || !strings.Contains(err.Error(), "trusted") {
		t.Fatalf("NewClient error = %v, want untrusted origin refusal", err)
	}
	if sink.count() != 0 || sink.received(master) {
		t.Fatalf("untrusted endpoint received %d request(s), secret seen=%v", sink.count(), sink.received(master))
	}

	// Trusting only one endpoint does not bless the other.
	a := &secretSink{response: "Auth=fake-oauth-token\nExpiry=3600\n"}
	authSrv := httptest.NewTestServer(t, a)
	authSrv.Start()
	syncSrv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"toVersion":"v1","nodes":[]}`))
	}))
	syncSrv.Start()
	_, err = NewClient(Options{
		Email:          "me@gmail.com",
		MasterToken:    master,
		BaseURL:        syncSrv.URL + "/v1",
		AuthURL:        authSrv.URL + "/auth",
		TrustedOrigins: []string{syncSrv.URL},
		HTTPClient:     syncSrv.Client(),
	})
	if err == nil || !strings.Contains(err.Error(), "trusted") {
		t.Fatalf("NewClient partially trusted error = %v, want auth origin untrusted refusal", err)
	}
	if a.count() != 0 || a.received(master) {
		t.Fatalf("untrusted auth endpoint received %d request(s), secret seen=%v", a.count(), a.received(master))
	}
}

func TestAuthRedirectBlocksCrossOriginAndDowngrade(t *testing.T) {
	const oauthCookie = "fake-oauth-cookie-secret"
	const master = "fake-master-secret"

	t.Run("cross-origin", func(t *testing.T) {
		sink := &secretSink{response: "Auth=stolen-token\n"}
		sinkSrv := httptest.NewTestServer(t, sink)
		sinkSrv.Start()
		origin := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, sinkSrv.URL+r.URL.Path, http.StatusTemporaryRedirect)
		}))
		origin.Start()

		a, err := newAuthClient(origin.Client(), origin.URL+"/auth", time.Now, []string{origin.URL})
		if err != nil {
			t.Fatalf("newAuthClient: %v", err)
		}
		if _, err := a.ExchangeToken(context.Background(), "me@gmail.com", oauthCookie, DeviceID("me@gmail.com")); err == nil || !strings.Contains(err.Error(), "cross-origin") {
			t.Fatalf("ExchangeToken error = %v, want cross-origin redirect refusal", err)
		}
		if _, _, err := a.OAuthToken(context.Background(), "me@gmail.com", master, DeviceID("me@gmail.com")); err == nil || !strings.Contains(err.Error(), "cross-origin") {
			t.Fatalf("OAuthToken error = %v, want cross-origin redirect refusal", err)
		}
		if sink.count() != 0 || sink.received(oauthCookie) || sink.received(master) {
			t.Fatalf("redirect target received %d request(s), cookie=%v master=%v", sink.count(), sink.received(oauthCookie), sink.received(master))
		}
	})

	t.Run("https downgrade", func(t *testing.T) {
		sink := &secretSink{response: "Auth=stolen-token\n"}
		sinkSrv := httptest.NewTestServer(t, sink)
		sinkSrv.Start()
		origin := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, sinkSrv.URL+r.URL.Path, http.StatusTemporaryRedirect)
		}))
		origin.StartTLS()
		defer origin.Close()

		c, err := NewClient(Options{
			Email:          "me@gmail.com",
			MasterToken:    master,
			BaseURL:        origin.URL + "/v1",
			AuthURL:        origin.URL + "/auth",
			TrustedOrigins: []string{origin.URL},
			HTTPClient:     origin.Client(),
		})
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		if err := c.Ping(context.Background()); err == nil || !strings.Contains(err.Error(), "downgrade") {
			t.Fatalf("Ping error = %v, want https downgrade redirect refusal", err)
		}
		if sink.count() != 0 || sink.received(master) {
			t.Fatalf("downgrade target received %d request(s), master=%v", sink.count(), sink.received(master))
		}
	})
}

func TestSyncRedirectBlocksCrossOrigin(t *testing.T) {
	const master = "fake-master-secret"
	const oauthToken = "fake-oauth-token"
	sink := &secretSink{}
	sinkSrv := httptest.NewTestServer(t, sink)
	sinkSrv.Start()

	var mu sync.Mutex
	origin := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/auth":
			_, _ = w.Write([]byte("Auth=" + oauthToken + "\nExpiry=3600\n"))
		default:
			http.Redirect(w, r, sinkSrv.URL+"/steal", http.StatusTemporaryRedirect)
		}
	}))
	origin.Start()

	c, err := NewClient(Options{
		Email:          "me@gmail.com",
		MasterToken:    master,
		BaseURL:        origin.URL + "/v1",
		AuthURL:        origin.URL + "/auth",
		TrustedOrigins: []string{origin.URL},
		HTTPClient:     origin.Client(),
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if _, err := c.Pages(context.Background()); err == nil || !strings.Contains(err.Error(), "cross-origin") {
		t.Fatalf("Pages error = %v, want cross-origin redirect refusal", err)
	}
	if sink.count() != 0 || sink.received(oauthToken) || sink.received(master) {
		t.Fatalf("sync redirect target received %d request(s), token=%v master=%v", sink.count(), sink.received(oauthToken), sink.received(master))
	}
}
