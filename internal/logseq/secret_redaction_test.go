package logseq_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/aries1980/lodo/internal/logseq"
)

func assertLogseqRedacted(t *testing.T, err error, forbidden ...string) {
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

func TestLogseqErrorsRedactResponseBodiesEndpointAndToken(t *testing.T) {
	const bodySecret = "fake-logseq-private-body"
	const endpointSecret = "fake-logseq-endpoint-secret"
	const token = "fake-logseq-token-secret"

	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "http error body", status: http.StatusBadGateway, body: "the graph contains " + bodySecret},
		{name: "json http error body", status: http.StatusInternalServerError, body: `{"error":"` + bodySecret + `"}`},
		{name: "app error body", status: http.StatusOK, body: `{"error":"` + bodySecret + `"}`},
		{name: "decode error body", status: http.StatusOK, body: `not-json-` + bodySecret},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			srv.Start()
			endpoint := srv.URL + "/api?key=" + url.QueryEscape(endpointSecret)
			client, err := logseq.NewClient(endpoint, token, srv.Client())
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.Pages(t.Context())
			assertLogseqRedacted(t, err, bodySecret, endpointSecret, token, srv.URL, endpoint)
		})
	}
}

type redactRoundTrip func(*http.Request) (*http.Response, error)

func (f redactRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestLogseqTransportErrorRedactsEndpointAndToken(t *testing.T) {
	const endpointSecret = "fake-transport-endpoint-secret"
	const token = "fake-logseq-token-secret"
	endpoint := "https://logseq.example/api?key=" + url.QueryEscape(endpointSecret)
	hc := &http.Client{Transport: redactRoundTrip(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("transport failed for " + endpoint + " token=" + token)
	})}
	client, err := logseq.NewClient(endpoint, token, hc)
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Pages(t.Context())
	assertLogseqRedacted(t, err, endpointSecret, token, "logseq.example", endpoint)
}

func TestLogseqAuthDenialBodyStillClassifiedSafely(t *testing.T) {
	const bodySecret = "fake-denial-secret"
	srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":"Access Denied: `+bodySecret+`"}`)
	}))
	srv.Start()
	client, err := logseq.NewClient(srv.URL+"/api", "token", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Pages(t.Context())
	assertLogseqRedacted(t, err, bodySecret, srv.URL)
	if !strings.Contains(strings.ToLower(err.Error()), "access denied") {
		t.Fatalf("error = %q, want the auth denial preserved", err)
	}
}
