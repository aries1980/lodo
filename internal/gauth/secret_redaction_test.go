package gauth_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/oauth2"

	"github.com/aries1980/lodo/internal/config"
	"github.com/aries1980/lodo/internal/gauth"
)

func assertGauthRedacted(t *testing.T, err error, forbidden ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error")
	}
	msg := err.Error()
	for _, bad := range forbidden {
		if bad != "" && strings.Contains(msg, bad) {
			t.Fatalf("error %q leaked %q", msg, bad)
		}
	}
}

func TestGauthExchangeErrorsRedactResponseBody(t *testing.T) {
	const descriptionSecret = "fake-oauth-description-secret"
	const bodySecret = "fake-oauth-body-secret"
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{
			name:   "json oauth error",
			status: http.StatusBadRequest,
			body:   `{"error":"invalid_grant","error_description":"` + descriptionSecret + `"}`,
			code:   "invalid_grant",
		},
		{
			name:   "non-json response body",
			status: http.StatusInternalServerError,
			body:   bodySecret,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			srv.Start()
			endpoint := oauth2.Endpoint{
				AuthURL:   srv.URL + "/authorize",
				TokenURL:  srv.URL + "/token",
				AuthStyle: oauth2.AuthStyleInParams,
			}
			_, err := gauth.Run(t.Context(), gauth.Inputs{
				Client:    credsPair(),
				Endpoint:  endpoint,
				Raise:     func(string) error { return nil },
				NoBrowser: true,
				Lines:     strings.NewReader("authorization-code-123\n"),
			})
			assertGauthRedacted(t, err, descriptionSecret, bodySecret, srv.URL)
			if tt.code != "" && !strings.Contains(err.Error(), tt.code) {
				t.Fatalf("error = %q, want safe oauth code %q preserved", err, tt.code)
			}
		})
	}
}

func TestGauthTokenRefreshErrorsRedactResponseBody(t *testing.T) {
	const bodySecret = "fake-refresh-body-secret"
	const descriptionSecret = "fake-refresh-description-secret"
	srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"invalid_grant","error_description":"`+descriptionSecret+`"}`)
	}))
	srv.Start()
	endpoint := oauth2.Endpoint{
		AuthURL:   srv.URL + "/authorize",
		TokenURL:  srv.URL + "/token",
		AuthStyle: oauth2.AuthStyleInParams,
	}
	g := config.GoogleCredentials{
		ClientID:     testClientID,
		ClientSecret: testClientSecret,
		RefreshToken: "1//stored-refresh-token",
	}
	src, err := gauth.TokenSourceWithScopes(context.Background(), endpoint, g, gauth.Scope)
	if err != nil {
		t.Fatalf("TokenSourceWithScopes: %v", err)
	}
	_, err = src.Token()
	assertGauthRedacted(t, err, descriptionSecret, bodySecret, srv.URL)
	if !strings.Contains(err.Error(), "invalid_grant") {
		t.Fatalf("error = %q, want invalid_grant preserved", err)
	}
}
