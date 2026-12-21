package redact

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/oauth2"
)

func TestSecretsReplacesLongestFirst(t *testing.T) {
	got := Secrets("token=abcdef and secret=fake", "abc", "abcdef", "fake", "")
	if strings.Contains(got, "abcdef") || strings.Contains(got, "fake") {
		t.Fatalf("Secrets left a secret behind: %q", got)
	}
	if !strings.Contains(got, Placeholder) {
		t.Fatalf("Secrets did not mark replacement: %q", got)
	}
}

func TestHTTPErrorUnwrapsURLAndRedactsEndpointAndSecrets(t *testing.T) {
	sentinel := errors.New("connection refused")
	raw := &url.Error{
		Op:  "Post",
		URL: "https://sync.example/v1?token=fake-endpoint-secret",
		Err: errors.New("dial tcp sync.example:443: " + sentinel.Error() + " token=fake-token-secret"),
	}
	err := HTTPError(raw, "https://sync.example/v1?token=fake-endpoint-secret", "fake-token-secret")
	msg := err.Error()
	for _, bad := range []string{"sync.example", "fake-endpoint-secret", "fake-token-secret"} {
		if strings.Contains(msg, bad) {
			t.Fatalf("HTTPError leaked %q: %q", bad, msg)
		}
	}
	if !strings.Contains(msg, "connection refused") {
		t.Fatalf("HTTPError lost the transport cause: %q", msg)
	}
}

func TestOAuthErrorKeepsSafeCodeOnly(t *testing.T) {
	err := OAuthError(&oauth2.RetrieveError{
		ErrorCode:        "invalid_grant",
		ErrorDescription: "secret description",
		Body:             []byte("secret body"),
	})
	if err == nil || !strings.Contains(err.Error(), "invalid_grant") {
		t.Fatalf("invalid_grant not preserved: %v", err)
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("OAuthError leaked the body: %q", err.Error())
	}

	unknown := OAuthError(&oauth2.RetrieveError{
		ErrorCode:        "secret-code",
		ErrorDescription: "secret description",
		Response:         &http.Response{StatusCode: 500},
	})
	if unknown == nil || strings.Contains(unknown.Error(), "secret") {
		t.Fatalf("unknown OAuth error leaked the body: %v", unknown)
	}
}
