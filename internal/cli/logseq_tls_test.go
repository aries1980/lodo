package cli

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aries1980/lodo/internal/config"
)

const logseqTLSConfigTail = `
scheduling:
  granularity: 15m
  window_days: 14
  timezone: Europe/London
calendar:
  provider: google
`

func writeLogseqTLSConfig(t *testing.T, dir, logseqYAML string) string {
	t.Helper()
	path := filepath.Join(dir, "config.yaml")
	body := "logseq:\n" + logseqYAML + logseqTLSConfigTail
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func logseqTLSHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`[]`))
	})
}

func newLogseqTLSServer(t *testing.T, name string) (*httptest.Server, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "lodo-tls-" + name},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:              []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewTestServer(t, logseqTLSHandler())
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{{
		Certificate: [][]byte{der},
		PrivateKey:  key,
	}}}
	srv.StartTLS()
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return srv, string(certPEM)
}

func TestCLIRejectsRemoteHTTPAndInsecure(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	tests := []struct {
		name      string
		logseq    string
		wantField string
		wantOther string
	}{
		{
			name:      "single remote http",
			logseq:    "  api_url: http://logseq.example/api\n",
			wantField: "logseq.api_url",
			wantOther: "https",
		},
		{
			name: "multi remote http",
			logseq: `  graphs:
    - {name: work, api_url: http://logseq.example/api}
`,
			wantField: "logseq.graphs[0].api_url",
			wantOther: "https",
		},
		{
			name:      "removed insecure",
			logseq:    "  api_url: https://logseq.example/api\n  insecure: true\n",
			wantField: "logseq.insecure",
			wantOther: "logseq.ca_file",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conf := writeLogseqTLSConfig(t, t.TempDir(), tt.logseq)
			code, out, errOut := runCLI(t, conf, "check")
			if code != 1 {
				t.Fatalf("exit = %d, want 1; stdout=%q stderr=%q", code, out, errOut)
			}
			if strings.TrimSpace(out) != "" {
				t.Fatalf("rejected config printed stdout: %q", out)
			}
			if !strings.Contains(errOut, tt.wantField) || !strings.Contains(errOut, tt.wantOther) {
				t.Fatalf("stderr = %q, want %q and %q", errOut, tt.wantField, tt.wantOther)
			}
		})
	}
}

func TestSingleGraphTrustedCA(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	srv, caPEM := newLogseqTLSServer(t, "single")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ca.pem"), []byte(caPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	conf := writeLogseqTLSConfig(t, dir, "  api_url: "+srv.URL+"/api\n  ca_file: ca.pem\n")
	cfg, err := config.Load(conf)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Logseq.CAFile != filepath.Join(dir, "ca.pem") {
		t.Fatalf("ca_file = %q, want config-relative resolution", cfg.Logseq.CAFile)
	}
	creds := config.Credentials{Logseq: config.LogseqCredentials{Token: "st-token"}}
	sources, err := buildSources(t.Context(), cfg, creds)
	if err != nil {
		t.Fatalf("buildSources: %v", err)
	}
	if len(sources) != 1 {
		t.Fatalf("sources = %d, want 1", len(sources))
	}
	if err := sources[0].Client.Ping(t.Context()); err != nil {
		t.Fatalf("Ping with trusted CA: %v", err)
	}
}

func TestMultiGraphTrustedCAPerGraphAndFallback(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	workSrv, workCA := newLogseqTLSServer(t, "work")
	familySrv, familyCA := newLogseqTLSServer(t, "family")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "work-ca.pem"), []byte(workCA), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "family-ca.pem"), []byte(familyCA), 0o600); err != nil {
		t.Fatal(err)
	}
	conf := writeLogseqTLSConfig(t, dir, `  ca_file: family-ca.pem
  graphs:
    - name: work
      api_url: `+workSrv.URL+`/api
      ca_file: work-ca.pem
    - name: family
      api_url: `+familySrv.URL+`/api
`)
	cfg, err := config.Load(conf)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	creds := config.Credentials{Logseq: config.LogseqCredentials{Token: "st-token"}}
	sources, err := buildSources(t.Context(), cfg, creds)
	if err != nil {
		t.Fatalf("buildSources: %v", err)
	}
	if len(sources) != 2 {
		t.Fatalf("sources = %d, want 2", len(sources))
	}
	for _, src := range sources {
		if err := src.Client.Ping(t.Context()); err != nil {
			t.Fatalf("graph %q Ping with trusted CA: %v", src.Name, err)
		}
	}
}

func TestUntrustedTLSRejectedByDefault(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	srv, _ := newLogseqTLSServer(t, "untrusted")
	dir := t.TempDir()
	conf := writeLogseqTLSConfig(t, dir, "  api_url: "+srv.URL+"/api\n")
	cfg, err := config.Load(conf)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	creds := config.Credentials{Logseq: config.LogseqCredentials{Token: "st-token"}}
	sources, err := buildSources(t.Context(), cfg, creds)
	if err != nil {
		t.Fatalf("buildSources: %v", err)
	}
	err = sources[0].Client.Ping(t.Context())
	if err == nil {
		t.Fatal("Ping accepted a self-signed server without a trusted CA")
	}
	if !strings.Contains(err.Error(), "logseq.ca_file") || strings.Contains(err.Error(), "insecure") {
		t.Fatalf("error = %q, want logseq.ca_file hint without insecure", err)
	}
}

func TestWrongTrustedCAStillRejected(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	srv, _ := newLogseqTLSServer(t, "target")
	_, otherCA := newLogseqTLSServer(t, "other")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "wrong-ca.pem"), []byte(otherCA), 0o600); err != nil {
		t.Fatal(err)
	}
	conf := writeLogseqTLSConfig(t, dir, "  api_url: "+srv.URL+"/api\n  ca_file: wrong-ca.pem\n")
	cfg, err := config.Load(conf)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	creds := config.Credentials{Logseq: config.LogseqCredentials{Token: "st-token"}}
	sources, err := buildSources(t.Context(), cfg, creds)
	if err != nil {
		t.Fatalf("buildSources: %v", err)
	}
	if err := sources[0].Client.Ping(t.Context()); err == nil {
		t.Fatal("Ping accepted a server whose certificate is not signed by the configured CA")
	} else if !strings.Contains(err.Error(), "logseq.ca_file") || strings.Contains(err.Error(), "insecure") {
		t.Fatalf("error = %q, want logseq.ca_file hint without insecure", err)
	}
}

func TestBuildSourcesRejectsProgrammaticInsecure(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	cfg := config.Config{Logseq: config.Logseq{
		APIURL:   "http://127.0.0.1:12315/api",
		Insecure: true,
	}}
	creds := config.Credentials{Logseq: config.LogseqCredentials{Token: "st-token"}}
	if _, err := buildSources(t.Context(), cfg, creds); err == nil {
		t.Fatal("buildSources accepted cfg.Logseq.Insecure")
	} else if !errors.Is(err, config.ErrLogseqInsecure) {
		t.Fatalf("error = %v, want ErrLogseqInsecure", err)
	}
}
