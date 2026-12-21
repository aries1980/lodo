package workspace

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func assertWorkspaceRedacted(t *testing.T, err error, forbidden ...string) {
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

func TestWorkspaceErrorsRedactResponseBodiesAndEndpoint(t *testing.T) {
	const bodySecret = "fake-workspace-private-body"
	const endpointSecret = "fake-workspace-endpoint-secret"
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "http error body", status: http.StatusInternalServerError, body: `{"error":"` + bodySecret + `"}`},
		{name: "decode error body", status: http.StatusOK, body: `not-json-` + bodySecret},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			srv.Start()
			base := srv.URL + "/" + endpointSecret
			c, err := NewClient(srv.Client(), base, "")
			if err != nil {
				t.Fatalf("NewClient: %v", err)
			}
			if _, err := c.Pages(context.Background()); err == nil {
				t.Fatal("Pages succeeded against an erroring server")
			} else {
				assertWorkspaceRedacted(t, err, bodySecret, endpointSecret, srv.URL, base)
			}
		})
	}
}
