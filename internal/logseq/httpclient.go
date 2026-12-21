package logseq

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net/http"
	"os"
	"strings"
)

// NewHTTPClient builds the verifying HTTP client for one Logseq endpoint.
// Empty caFile uses the system trust store; a non-empty path adds the PEM
// certificates in that file to the system roots. TLS verification is never
// disabled.
func NewHTTPClient(caFile string) (*http.Client, error) {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, fmt.Errorf("logseq http client: default transport is not *http.Transport")
	}
	tr := base.Clone()
	if tr.TLSClientConfig == nil {
		tr.TLSClientConfig = &tls.Config{}
	} else {
		tr.TLSClientConfig = tr.TLSClientConfig.Clone()
	}
	tr.TLSClientConfig.InsecureSkipVerify = false

	caFile = strings.TrimSpace(caFile)
	if caFile != "" {
		pemData, err := os.ReadFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("logseq.ca_file %q: %w", caFile, err)
		}
		roots, err := x509.SystemCertPool()
		if err != nil {
			return nil, fmt.Errorf("logseq.ca_file %q: load system trust store: %w", caFile, err)
		}
		if roots == nil {
			roots = x509.NewCertPool()
		}
		if !roots.AppendCertsFromPEM(pemData) {
			return nil, fmt.Errorf("logseq.ca_file %q: no PEM certificates found", caFile)
		}
		tr.TLSClientConfig.RootCAs = roots
	}
	return &http.Client{Timeout: DefaultTimeout, Transport: tr}, nil
}
