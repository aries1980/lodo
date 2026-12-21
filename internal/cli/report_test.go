package cli

import (
	"net/http"
	"testing"

	"github.com/aries1980/lodo/internal/logseq"
)

func TestLogseqHTTPClientDefaultsToVerification(t *testing.T) {
	hc, err := logseq.NewHTTPClient("")
	if err != nil {
		t.Fatalf("NewHTTPClient: %v", err)
	}
	if hc == nil || hc.Timeout != logseq.DefaultTimeout {
		t.Fatalf("client = %+v, want default timeout", hc)
	}
	transport, ok := hc.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport is %T, want *http.Transport", hc.Transport)
	}
	if transport.TLSClientConfig != nil && transport.TLSClientConfig.InsecureSkipVerify {
		t.Fatal("default Logseq transport must verify TLS")
	}

	// Cloning must not flip the process-wide transport to insecure.
	if def, ok := http.DefaultTransport.(*http.Transport); ok && def.TLSClientConfig != nil && def.TLSClientConfig.InsecureSkipVerify {
		t.Fatal("DefaultTransport was left insecure")
	}
}
