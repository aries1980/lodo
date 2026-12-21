package keep

import (
	"fmt"
	"net/http"
	"strings"
)

// GuardRedirects returns a shallow copy of hc whose redirect policy refuses
// cross-origin and HTTPS-to-HTTP downgrade redirects before the next hop is
// sent. Any caller-supplied policy still runs after the safety check.
func GuardRedirects(hc *http.Client) *http.Client {
	if hc == nil {
		hc = &http.Client{}
	}
	clone := *hc
	previous := hc.CheckRedirect
	clone.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if err := CheckRedirect(req, via); err != nil {
			return err
		}
		if previous != nil {
			return previous(req, via)
		}
		return nil
	}
	return &clone
}

// CheckRedirect is the redirect policy for credential-bearing Keep clients:
// same-origin hops are allowed, while a changed origin or a scheme downgrade
// is rejected before any secret reaches the target.
func CheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) == 0 {
		return nil
	}
	if len(via) >= 10 {
		return fmt.Errorf("stopped after 10 redirects")
	}
	prev := via[len(via)-1].URL
	next := req.URL
	if prev == nil || next == nil {
		return fmt.Errorf("redirect without an origin blocked")
	}
	if next.User != nil {
		return fmt.Errorf("redirect with credentials blocked")
	}
	if strings.EqualFold(prev.Scheme, "https") && !strings.EqualFold(next.Scheme, "https") {
		return fmt.Errorf("https-to-http downgrade redirect to %s blocked", endpointOrigin(next))
	}
	if endpointOrigin(prev) != endpointOrigin(next) {
		return fmt.Errorf("cross-origin redirect from %s to %s blocked", endpointOrigin(prev), endpointOrigin(next))
	}
	return nil
}
