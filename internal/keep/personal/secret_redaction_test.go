package personal

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func assertPersonalRedacted(t *testing.T, err error, forbidden ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error")
	}
	msg := err.Error()
	for _, bad := range forbidden {
		if bad == "" {
			continue
		}
		if strings.Contains(msg, bad) {
			t.Fatalf("error %q leaked %q", msg, bad)
		}
	}
}

type redactTransport func(*http.Request) (*http.Response, error)

func (f redactTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestAuthErrorsRedactEndpointCookieAndBody(t *testing.T) {
	const bodySecret = "fake-auth-private-body"
	const endpointSecret = "fake-auth-endpoint-secret"
	const oauthCookie = "fake-oauth-cookie-secret"

	t.Run("non-2xx status", func(t *testing.T) {
		srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, "Error=BadAuthentication\nErrorDetail="+bodySecret+"\n")
		}))
		srv.Start()
		endpoint := srv.URL + "/auth?key=" + url.QueryEscape(endpointSecret)
		a, err := newAuthClient(srv.Client(), endpoint, time.Now, []string{srv.URL})
		if err != nil {
			t.Fatalf("newAuthClient: %v", err)
		}
		_, err = a.ExchangeToken(context.Background(), "me@gmail.com", oauthCookie, DeviceID("me@gmail.com"))
		assertPersonalRedacted(t, err, bodySecret, endpointSecret, oauthCookie, srv.URL, endpoint)
	})

	t.Run("denied response fields", func(t *testing.T) {
		srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "Error=BadAuthentication\nErrorDetail="+bodySecret+"\n")
		}))
		srv.Start()
		a, err := newAuthClient(srv.Client(), srv.URL+"/auth", time.Now, []string{srv.URL})
		if err != nil {
			t.Fatalf("newAuthClient: %v", err)
		}
		_, err = a.ExchangeToken(context.Background(), "me@gmail.com", oauthCookie, DeviceID("me@gmail.com"))
		assertPersonalRedacted(t, err, bodySecret, endpointSecret, oauthCookie, srv.URL)
	})

	t.Run("transport error", func(t *testing.T) {
		endpoint := "https://auth.example/auth?key=" + url.QueryEscape(endpointSecret)
		hc := &http.Client{Transport: redactTransport(func(req *http.Request) (*http.Response, error) {
			return nil, errors.New("transport failed for " + endpoint + " with " + oauthCookie)
		})}
		a, err := newAuthClient(hc, endpoint, time.Now, []string{"https://auth.example"})
		if err != nil {
			t.Fatalf("newAuthClient: %v", err)
		}
		_, err = a.ExchangeToken(context.Background(), "me@gmail.com", oauthCookie, DeviceID("me@gmail.com"))
		assertPersonalRedacted(t, err, bodySecret, endpointSecret, oauthCookie, "auth.example")
	})

	t.Run("master token transport error", func(t *testing.T) {
		const masterToken = "fake-master-token-secret"
		endpoint := "https://auth.example/auth?key=" + url.QueryEscape(endpointSecret)
		hc := &http.Client{Transport: redactTransport(func(req *http.Request) (*http.Response, error) {
			return nil, errors.New("transport failed for " + endpoint + " with " + masterToken)
		})}
		a, err := newAuthClient(hc, endpoint, time.Now, []string{"https://auth.example"})
		if err != nil {
			t.Fatalf("newAuthClient: %v", err)
		}
		_, _, err = a.OAuthToken(context.Background(), "me@gmail.com", masterToken, DeviceID("me@gmail.com"))
		assertPersonalRedacted(t, err, bodySecret, endpointSecret, masterToken, "auth.example")
	})
}

func TestSyncErrorsRedactEndpointBodyAndMasterToken(t *testing.T) {
	const bodySecret = "fake-sync-private-body"
	const endpointSecret = "fake-sync-endpoint-secret"
	const master = "fake-master-token-secret"

	srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth":
			_, _ = io.WriteString(w, "Auth=fake-oauth-token\nExpiry=3600\n")
		default:
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":"`+bodySecret+`"}`)
		}
	}))
	srv.Start()
	base := srv.URL + "/" + endpointSecret
	c, err := NewClient(Options{
		Email:          "me@gmail.com",
		MasterToken:    master,
		BaseURL:        base,
		AuthURL:        srv.URL + "/auth",
		TrustedOrigins: []string{srv.URL},
		HTTPClient:     srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if _, err := c.Pages(context.Background()); err == nil {
		t.Fatal("Pages succeeded against an erroring server")
	} else {
		assertPersonalRedacted(t, err, bodySecret, endpointSecret, master, srv.URL, base)
	}
}
