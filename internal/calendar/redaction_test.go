package calendar

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func assertCalendarRedacted(t *testing.T, err error, forbidden ...string) {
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

func TestCalendarErrorsRedactResponseBodiesAndEndpoint(t *testing.T) {
	const bodySecret = "fake-calendar-private-body"
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "http error body", status: http.StatusForbidden, body: `{"error":{"code":403,"message":"` + bodySecret + `"}}`},
		{name: "decode error body", status: http.StatusOK, body: `not-json-` + bodySecret},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			srv.Start()
			c, err := NewClient(srv.Client(), "primary", srv.URL)
			if err != nil {
				t.Fatalf("NewClient: %v", err)
			}
			_, err = c.List(t.Context(), london32(t), london32(t).Add(time.Hour))
			assertCalendarRedacted(t, err, bodySecret, srv.URL)
		})
	}
}

type redactRoundTrip func(*http.Request) (*http.Response, error)

func (f redactRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestCalendarOAuthErrorsRedactResponseBodiesAndEndpoint(t *testing.T) {
	const descriptionSecret = "fake-oauth-description-secret"
	const bodySecret = "fake-oauth-body-secret"
	const codeSecret = "fake-oauth-code-secret"

	t.Run("invalid_grant preserves only safe code", func(t *testing.T) {
		hc := &http.Client{Transport: redactRoundTrip(func(*http.Request) (*http.Response, error) {
			return nil, &oauth2.RetrieveError{
				ErrorCode:        "invalid_grant",
				ErrorDescription: descriptionSecret,
				Body:             []byte(bodySecret),
			}
		})}
		c, err := NewClient(hc, "primary", "https://www.example.com")
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		_, err = c.List(t.Context(), london32(t), london32(t).Add(time.Hour))
		assertCalendarRedacted(t, err, descriptionSecret, bodySecret, "www.example.com")
		if !strings.Contains(err.Error(), "invalid_grant") || !strings.Contains(err.Error(), "lodo auth google") {
			t.Fatalf("error = %q, want invalid_grant reauth guidance", err)
		}
	})

	t.Run("unknown oauth body is dropped", func(t *testing.T) {
		hc := &http.Client{Transport: redactRoundTrip(func(*http.Request) (*http.Response, error) {
			return nil, &oauth2.RetrieveError{
				ErrorCode:        codeSecret,
				ErrorDescription: descriptionSecret,
				Body:             []byte(bodySecret),
			}
		})}
		c, err := NewClient(hc, "primary", "https://www.example.com")
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		_, err = c.List(t.Context(), london32(t), london32(t).Add(time.Hour))
		assertCalendarRedacted(t, err, descriptionSecret, bodySecret, codeSecret, "www.example.com")
	})
}
