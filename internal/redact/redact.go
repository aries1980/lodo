// Package redact keeps secrets, private response bodies and endpoint URLs out
// of diagnostics at the point errors are constructed.
package redact

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"golang.org/x/oauth2"
)

// Placeholder marks a value removed from a diagnostic.
const Placeholder = "[REDACTED]"

// Secrets replaces every non-empty secret in s, longest first so overlapping
// values cannot leave a suffix behind.
func Secrets(s string, secrets ...string) string {
	seen := make(map[string]bool, len(secrets))
	unique := make([]string, 0, len(secrets))
	for _, secret := range secrets {
		if secret == "" || seen[secret] {
			continue
		}
		seen[secret] = true
		unique = append(unique, secret)
	}
	sort.SliceStable(unique, func(i, j int) bool { return len(unique[i]) > len(unique[j]) })
	for _, secret := range unique {
		s = strings.ReplaceAll(s, secret, Placeholder)
	}
	return s
}

// EndpointParts returns the spellings of an endpoint that transport errors can
// carry: the raw value, host:port, and hostname.
func EndpointParts(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := []string{raw}
	u, err := url.Parse(raw)
	if err != nil {
		return parts
	}
	if u.Host != "" {
		parts = append(parts, u.Host)
	}
	if u.Hostname() != "" {
		parts = append(parts, u.Hostname())
	}
	return parts
}

// Status formats an HTTP status code without trusting the server's reason
// phrase.
func Status(code int) string {
	if text := http.StatusText(code); text != "" {
		return fmt.Sprintf("%d %s", code, text)
	}
	return fmt.Sprintf("%d", code)
}

// OAuthCode returns an allowlisted OAuth error code, or "" for anything else.
func OAuthCode(code string) string {
	code = strings.ToLower(strings.TrimSpace(code))
	switch code {
	case "invalid_request", "unauthorized_client", "access_denied",
		"unsupported_response_type", "invalid_scope", "server_error",
		"temporarily_unavailable", "invalid_grant", "invalid_client",
		"invalid_token", "insufficient_scope":
		return code
	default:
		return ""
	}
}

// OAuthError replaces an oauth2 token-endpoint error with a safe diagnostic.
// It keeps the *oauth2.RetrieveError type and invalid_grant code so callers
// can still classify revoked grants, without exposing body/description/URI.
func OAuthError(err error) error {
	if err == nil {
		return nil
	}
	var retrieveErr *oauth2.RetrieveError
	if !errors.As(err, &retrieveErr) {
		return err
	}
	code := OAuthCode(retrieveErr.ErrorCode)
	if code == "" && len(retrieveErr.Body) > 0 {
		var body struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(retrieveErr.Body, &body) == nil {
			code = OAuthCode(body.Error)
		}
	}
	if code != "" {
		return &oauth2.RetrieveError{ErrorCode: code}
	}
	if retrieveErr.Response != nil && retrieveErr.Response.StatusCode != 0 {
		return fmt.Errorf("oauth2: token request failed (HTTP %d)", retrieveErr.Response.StatusCode)
	}
	return errors.New("oauth2: token request failed")
}

// HTTPError sanitizes a transport error: it removes the request URL, OAuth
// response bodies, endpoint spellings and known secret values.
func HTTPError(err error, endpoint string, secrets ...string) error {
	if err == nil {
		return nil
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	err = OAuthError(err)
	hidden := append(EndpointParts(endpoint), secrets...)
	msg := Secrets(err.Error(), hidden...)
	if msg == err.Error() {
		return err
	}
	return &textError{msg: msg, err: err}
}

// Error replaces known secrets in an already-constructed error's text while
// preserving errors.Is/As.
func Error(err error, secrets ...string) error {
	if err == nil {
		return nil
	}
	msg := Secrets(err.Error(), secrets...)
	if msg == err.Error() {
		return err
	}
	return &textError{msg: msg, err: err}
}

type textError struct {
	msg string
	err error
}

func (e *textError) Error() string { return e.msg }
func (e *textError) Unwrap() error { return e.err }
