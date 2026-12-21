package keep

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// Production origins the official and personal Keep transports speak to.
// Endpoint overrides must match these origins or be explicitly trusted.
const (
	ProductionAuthOrigin      = "https://android.clients.google.com"
	ProductionSyncOrigin      = "https://www.googleapis.com"
	ProductionWorkspaceOrigin = "https://keep.googleapis.com"
)

// ValidateEndpointURL checks that raw is an absolute http(s) URL with a host
// and no embedded credentials, and that plain HTTP is confined to loopback.
func ValidateEndpointURL(raw string) error {
	u, _, err := parseEndpoint(raw)
	if err != nil {
		return err
	}
	if u.Scheme != "https" && !IsLoopbackHost(u.Hostname()) {
		return fmt.Errorf("endpoint %q must use https (plain http only on loopback)", raw)
	}
	return nil
}

// ValidateEndpoint validates raw and returns its canonical origin. The
// production origin is always trusted; any other origin must appear in
// trustedOrigins and must not send credentials over plain HTTP off loopback.
func ValidateEndpoint(raw, productionOrigin string, trustedOrigins []string) (string, error) {
	u, origin, err := parseEndpoint(raw)
	if err != nil {
		return "", err
	}
	if origin == productionOrigin {
		return origin, nil
	}
	if u.Scheme != "https" && !IsLoopbackHost(u.Hostname()) {
		return "", fmt.Errorf("endpoint %q must use https (plain http only on loopback)", raw)
	}
	for _, candidate := range trustedOrigins {
		trusted, err := ParseTrustedOrigin(candidate)
		if err != nil {
			return "", fmt.Errorf("trusted origin %q: %w", candidate, err)
		}
		if trusted == origin {
			return origin, nil
		}
	}
	return "", fmt.Errorf("endpoint %q origin %s is not trusted; add it to keep.trusted_origins in credentials.json or set LODO_KEEP_TRUSTED_ORIGINS", raw, origin)
}

// ParseTrustedOrigin validates one explicitly trusted origin and returns its
// canonical scheme://host[:port] form. Paths, queries, fragments and userinfo
// are refused so the trust entry names an origin, not a moving target.
func ParseTrustedOrigin(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	u, err := url.Parse(trimmed)
	if err == nil {
		u.Scheme = strings.ToLower(u.Scheme)
	}
	if err != nil || u.Opaque != "" || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", fmt.Errorf("must be an absolute origin (scheme://host[:port])")
	}
	if u.Hostname() == "" {
		return "", fmt.Errorf("must be an absolute origin (scheme://host[:port])")
	}
	return endpointOrigin(u), nil
}

// IsLoopbackHost reports whether host names the local machine.
func IsLoopbackHost(host string) bool {
	h := strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func parseEndpoint(raw string) (*url.URL, string, error) {
	trimmed := strings.TrimSpace(raw)
	u, err := url.Parse(trimmed)
	if err == nil {
		u.Scheme = strings.ToLower(u.Scheme)
	}
	if err != nil || u.Opaque != "" || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, "", fmt.Errorf("must be an absolute http(s) URL")
	}
	if u.User != nil {
		return nil, "", fmt.Errorf("must not include userinfo")
	}
	if u.Fragment != "" {
		return nil, "", fmt.Errorf("must not include a fragment")
	}
	if u.Hostname() == "" {
		return nil, "", fmt.Errorf("must be an absolute http(s) URL")
	}
	return u, endpointOrigin(u), nil
}

func endpointOrigin(u *url.URL) string {
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port != "" {
		return scheme + "://" + host + ":" + port
	}
	return scheme + "://" + host
}
