package personal

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aries1980/lodo/internal/keep"
)

const (
	// AuthURL is Google's production auth endpoint, bound to the Play auth
	// origin. Custom endpoints must be explicitly trusted.
	AuthURL = keep.ProductionAuthOrigin + "/auth"

	keepService   = "oauth2:https://www.googleapis.com/auth/memento https://www.googleapis.com/auth/reminders"
	keepApp       = "com.google.android.keep"
	keepClientSig = "38918a453d07199354f8b19af05ec6562ced5788"
	authUserAgent = "GoogleAuth/1.4"
)

// DeviceID derives the stable Android id used for one account. The value is
// not secret; deriving it from the email keeps re-authentication on the same
// pseudo-device without storing another setting.
func DeviceID(email string) string {
	sum := sha256.Sum256([]byte("lodo-keep:" + strings.ToLower(strings.TrimSpace(email))))
	return fmt.Sprintf("%x", sum[:8])
}

// authClient exchanges a browser oauth_token cookie for a master token and a
// master token for the short-lived OAuth token the notes API accepts.
type authClient struct {
	http *http.Client
	url  string
	now  func() time.Time
}

// ExchangeToken exchanges a browser oauth_token cookie for a master token
// with the production auth endpoint. It is the CLI's entry point.
func ExchangeToken(ctx context.Context, email, oauthToken, deviceID string) (string, error) {
	a, err := newAuthClient(nil, "", nil, nil)
	if err != nil {
		return "", err
	}
	return a.ExchangeToken(ctx, email, oauthToken, deviceID)
}

// VerifyMasterToken checks that a master token still mints a Keep OAuth
// token. It deliberately does not sync notes.
func VerifyMasterToken(ctx context.Context, email, masterToken, deviceID string) error {
	a, err := newAuthClient(nil, "", nil, nil)
	if err != nil {
		return err
	}
	_, _, err = a.OAuthToken(ctx, email, masterToken, deviceID)
	return err
}

func newAuthClient(hc *http.Client, endpoint string, now func() time.Time, trustedOrigins []string) (*authClient, error) {
	if hc == nil {
		hc = defaultHTTPClient(30 * time.Second)
	}
	if strings.TrimSpace(endpoint) == "" {
		endpoint = AuthURL
	}
	if _, err := keep.ValidateEndpoint(endpoint, keep.ProductionAuthOrigin, trustedOrigins); err != nil {
		return nil, fmt.Errorf("keep auth: %w", err)
	}
	if now == nil {
		now = time.Now
	}
	return &authClient{http: keep.GuardRedirects(hc), url: endpoint, now: now}, nil
}

// ExchangeToken turns the browser oauth_token cookie into the long-lived
// master token gkeepapi-style clients store. The caller must have signed in
// to Google in a browser; Lodo never sees the account password.
func (a *authClient) ExchangeToken(ctx context.Context, email, oauthToken, deviceID string) (string, error) {
	form := url.Values{}
	form.Set("accountType", "HOSTED_OR_GOOGLE")
	form.Set("Email", email)
	form.Set("has_permission", "1")
	form.Set("add_account", "1")
	form.Set("ACCESS_TOKEN", "1")
	form.Set("Token", oauthToken)
	form.Set("service", "ac2dm")
	form.Set("source", "android")
	form.Set("androidId", deviceID)
	form.Set("device_country", "us")
	form.Set("operatorCountry", "us")
	form.Set("lang", "en")
	form.Set("sdk_version", "17")
	form.Set("google_play_services_version", "240913000")
	form.Set("client_sig", keepClientSig)
	form.Set("callerSig", keepClientSig)
	form.Set("droidguard_results", "dummy123")

	values, err := a.post(ctx, form)
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(values.Get("Token"))
	if token == "" {
		return "", authFailure("keep denied access: the browser oauth_token was rejected; sign in again and copy a fresh oauth_token cookie", values)
	}
	return token, nil
}

// OAuthToken exchanges a master token for the OAuth token the notes API
// accepts. The returned expiry is conservative when Google omits one.
func (a *authClient) OAuthToken(ctx context.Context, email, masterToken, deviceID string) (string, time.Time, error) {
	form := url.Values{}
	form.Set("accountType", "HOSTED_OR_GOOGLE")
	form.Set("Email", email)
	form.Set("has_permission", "1")
	form.Set("EncryptedPasswd", masterToken)
	form.Set("service", keepService)
	form.Set("source", "android")
	form.Set("androidId", deviceID)
	form.Set("app", keepApp)
	form.Set("client_sig", keepClientSig)
	form.Set("device_country", "us")
	form.Set("operatorCountry", "us")
	form.Set("lang", "en")
	form.Set("sdk_version", "17")
	form.Set("google_play_services_version", "240913000")

	values, err := a.post(ctx, form)
	if err != nil {
		return "", time.Time{}, err
	}
	token := strings.TrimSpace(values.Get("Auth"))
	if token == "" {
		return "", time.Time{}, authFailure("keep denied access: the master token was rejected; re-run `lodo auth keep --source <name>`", values)
	}
	expiry := a.now().Add(50 * time.Minute)
	if raw := strings.TrimSpace(values.Get("Expiry")); raw != "" {
		if seconds, err := time.ParseDuration(raw + "s"); err == nil {
			expiry = a.now().Add(seconds)
		}
	}
	return token, expiry, nil
}

func (a *authClient) post(ctx context.Context, form url.Values) (url.Values, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.url, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("keep auth: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("User-Agent", authUserAgent)

	resp, err := a.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("keep auth: %s: %w", a.url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("keep auth: read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("keep auth: %s: HTTP %s: %s", a.url, resp.Status, snippet(data))
	}
	return parseAuthResponse(data), nil
}

// parseAuthResponse accepts both response shapes Google uses: newline
// separated Key=Value lines (the Android auth endpoint) and a URL query
// string. Values are not URL-decoded twice; the token is opaque.
func parseAuthResponse(data []byte) url.Values {
	values := url.Values{}
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if strings.Contains(line, "&") {
			if parsed, err := url.ParseQuery(line); err == nil {
				for k, vs := range parsed {
					for _, v := range vs {
						values.Set(k, v)
					}
				}
				continue
			}
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		values.Set(strings.TrimSpace(k), strings.TrimSpace(v))
	}
	return values
}

func authFailure(prefix string, values url.Values) error {
	code := strings.TrimSpace(values.Get("Error"))
	detail := strings.TrimSpace(values.Get("ErrorDetail"))
	switch {
	case code == "" && detail == "":
		return fmt.Errorf("%s", prefix)
	case detail == "":
		return fmt.Errorf("%s (%s)", prefix, code)
	case code == "":
		return fmt.Errorf("%s (%s)", prefix, detail)
	default:
		return fmt.Errorf("%s (%s: %s)", prefix, code, detail)
	}
}

// defaultHTTPClient builds the client the Android auth endpoint and the
// mobile notes API expect. It must keep ALPN and HTTP/2 enabled: Google's
// frontend answers an ALPN-less TLS connection with an HTTP/2 connection
// preface, which an HTTP/1.1 parser reports as a malformed response.
func defaultHTTPClient(timeout time.Duration) *http.Client {
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return &http.Client{Timeout: timeout}
	}
	tr := transport.Clone()
	tr.ForceAttemptHTTP2 = true
	return &http.Client{Timeout: timeout, Transport: tr}
}

func snippet(data []byte) string {
	const at = 300
	s := strings.TrimSpace(string(data))
	if len(s) > at {
		return s[:at] + "…"
	}
	return s
}
