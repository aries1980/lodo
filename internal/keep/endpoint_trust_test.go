package keep_test

import (
	"strings"
	"testing"

	"github.com/aries1980/lodo/internal/keep"
)

func TestEndpointTrustRules(t *testing.T) {
	const prod = "https://www.googleapis.com"
	if err := keep.ValidateEndpointURL("https://www.googleapis.com/notes/v1"); err != nil {
		t.Fatalf("production https endpoint rejected: %v", err)
	}
	if err := keep.ValidateEndpointURL("http://127.0.0.1:8080/v1"); err != nil {
		t.Fatalf("loopback http endpoint rejected: %v", err)
	}
	if err := keep.ValidateEndpointURL("http://sync.example/v1"); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("remote http endpoint error = %v, want https refusal", err)
	}
	if err := keep.ValidateEndpointURL("sync.example/v1"); err == nil || !strings.Contains(err.Error(), "absolute") {
		t.Fatalf("relative endpoint error = %v, want absolute URL refusal", err)
	}
	if err := keep.ValidateEndpointURL("https://user:pass@sync.example/v1"); err == nil {
		t.Fatal("endpoint accepted userinfo in URL")
	}

	if _, err := keep.ValidateEndpoint("https://www.googleapis.com/notes/v1", prod, nil); err != nil {
		t.Fatalf("production origin rejected without explicit trust: %v", err)
	}
	if _, err := keep.ValidateEndpoint("https://proxy.example/notes/v1", prod, nil); err == nil || !strings.Contains(err.Error(), "not trusted") {
		t.Fatalf("untrusted proxy error = %v, want not trusted", err)
	}
	if origin, err := keep.ValidateEndpoint("https://proxy.example/notes/v1", prod, []string{"https://proxy.example"}); err != nil || origin != "https://proxy.example" {
		t.Fatalf("trusted proxy = (%q, %v), want origin", origin, err)
	}
	if _, err := keep.ValidateEndpoint("http://127.0.0.1:8080/v1", prod, []string{"http://127.0.0.1:8080"}); err != nil {
		t.Fatalf("trusted loopback http rejected: %v", err)
	}
	if _, err := keep.ValidateEndpoint("http://proxy.example/v1", prod, []string{"http://proxy.example"}); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("trusted remote http error = %v, want https refusal", err)
	}
	if _, err := keep.ValidateEndpoint("https://www.googleapis.com:443/notes/v1", "https://www.googleapis.com", nil); err != nil {
		t.Fatalf("default port production endpoint rejected: %v", err)
	}
}
