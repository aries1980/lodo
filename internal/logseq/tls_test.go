package logseq_test

import (
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aries1980/lodo/internal/logseq"
)

func TestClientRejectsRemotePlainHTTP(t *testing.T) {
	for _, raw := range []string{
		"http://logseq.example/api",
		"http://192.168.1.5:12315/api",
		"http://localhost.example/api",
	} {
		t.Run(raw, func(t *testing.T) {
			if _, err := logseq.NewClient(raw, token, nil); err == nil {
				t.Fatalf("NewClient(%q) accepted remote plain HTTP", raw)
			} else if !strings.Contains(err.Error(), "https") || !strings.Contains(err.Error(), "loopback") {
				t.Fatalf("NewClient(%q) error = %q, want https/loopback refusal", raw, err)
			}
			if _, err := logseq.NewClientForFlavour(raw, token, nil, logseq.FlavourDB); err == nil {
				t.Fatalf("NewClientForFlavour(%q) accepted remote plain HTTP", raw)
			}
		})
	}
}

func TestClientAcceptsLoopbackHTTPAndHTTPS(t *testing.T) {
	for _, raw := range []string{
		"http://127.0.0.1:12315/api",
		"http://localhost:12315/api",
		"http://[::1]:12315/api",
		"https://logseq.example/api",
	} {
		if _, err := logseq.NewClient(raw, token, nil); err != nil {
			t.Fatalf("NewClient(%q): %v", raw, err)
		}
	}
}

func TestHTTPClientTrustsCAAndKeepsVerification(t *testing.T) {
	srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	srv.StartTLS()

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	caFile := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(caFile, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}

	hc, err := logseq.NewHTTPClient(caFile)
	if err != nil {
		t.Fatalf("NewHTTPClient: %v", err)
	}
	if hc == nil || hc.Timeout != logseq.DefaultTimeout {
		t.Fatalf("client = %+v, want default timeout", hc)
	}
	transport, ok := hc.Transport.(*http.Transport)
	if !ok || transport.TLSClientConfig == nil || transport.TLSClientConfig.RootCAs == nil {
		t.Fatalf("transport = %#v, want TLS config with custom RootCAs", hc.Transport)
	}
	if transport.TLSClientConfig.InsecureSkipVerify {
		t.Fatal("trusted CA client disabled TLS verification")
	}

	client, err := logseq.NewClient(srv.URL+"/api", token, hc)
	if err != nil {
		t.Fatal(err)
	}
	pages, err := client.Pages(t.Context())
	if err != nil {
		t.Fatalf("Pages with trusted CA: %v", err)
	}
	if len(pages) != 0 {
		t.Fatalf("pages = %+v, want empty stub response", pages)
	}

	// Without the CA file the same self-signed server must still be rejected,
	// and the hint must point at the CA configuration rather than insecure.
	def, err := logseq.NewHTTPClient("")
	if err != nil {
		t.Fatalf("NewHTTPClient(empty): %v", err)
	}
	defClient, err := logseq.NewClient(srv.URL+"/api", token, def)
	if err != nil {
		t.Fatal(err)
	}
	_, err = defClient.Pages(t.Context())
	if err == nil {
		t.Fatal("Pages succeeded against an untrusted TLS server by default")
	}
	if !strings.Contains(err.Error(), "logseq.ca_file") {
		t.Fatalf("TLS error = %q, want logseq.ca_file hint", err)
	}
	if strings.Contains(err.Error(), "insecure") {
		t.Fatalf("TLS error = %q, must not suggest removed insecure option", err)
	}
}

func TestHTTPClientRejectsBadCAFiles(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.pem")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	garbage := filepath.Join(dir, "garbage.pem")
	if err := os.WriteFile(garbage, []byte("not a certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(dir, "missing.pem"), empty, garbage} {
		t.Run(filepath.Base(path), func(t *testing.T) {
			hc, err := logseq.NewHTTPClient(path)
			if err == nil || hc != nil {
				t.Fatalf("NewHTTPClient(%q) = (%v, %v), want CA file error", path, hc, err)
			}
			if !strings.Contains(err.Error(), "ca_file") || !strings.Contains(err.Error(), path) {
				t.Fatalf("error = %q, want ca_file naming %q", err, path)
			}
		})
	}
}
