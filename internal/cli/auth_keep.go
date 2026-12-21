package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/x/term"

	"github.com/aries1980/lodo/internal/config"
	"github.com/aries1980/lodo/internal/keep/personal"
	"github.com/aries1980/lodo/internal/parse"
	"github.com/aries1980/lodo/internal/termtext"
	"github.com/aries1980/lodo/internal/theme"
)

// These are variables so tests can stub the network exchange.
var (
	keepExchangeToken     = personal.ExchangeToken
	keepVerifyMasterToken = personal.VerifyMasterToken
)

// runAuthKeep stores one personal Keep account's master token. The browser
// oauth_token is exchanged immediately and never persisted; only the master
// token and the account email reach credentials.json.
func runAuthKeep(ctx context.Context, opts *options, source, email, masterToken, oauthToken string) error {
	slug := parse.Slugify(strings.TrimSpace(source))
	if slug == "" {
		return fail(fmt.Errorf("--source: name a Keep source (e.g. personal); it must slugify to a non-empty key"))
	}
	path, err := config.DefaultCredentialsPath()
	if err != nil {
		return fail(fmt.Errorf("locate the credentials file: %w", err))
	}
	creds, err := config.ReadFileCredentials(path)
	if err != nil {
		if !containsNotFoundMsg(err.Error()) {
			return fail(err)
		}
		creds = config.Credentials{}
	}
	email = strings.TrimSpace(email)
	if email == "" {
		email = creds.EmailForKeepSource(slug)
	}
	if email == "" {
		if cfgPath, cfgErr := config.DefaultConfigPath(); cfgErr == nil {
			if cfg, cfgErr := config.Load(cfgPath); cfgErr == nil {
				for _, s := range cfg.Keep.Sources {
					if parse.Slugify(s.Name) == slug {
						email = strings.TrimSpace(s.Email)
						break
					}
				}
			}
		}
	}
	if email == "" {
		return fail(fmt.Errorf("--email: the Google account for source %q is required (or set %s)", slug, config.KeepEmailEnvVar(slug)))
	}

	if strings.TrimSpace(masterToken) == "" {
		token := normalizeOAuthToken(oauthToken)
		if token == "" {
			token = promptOAuthToken(opts, slug, email)
			if token == "" {
				return fail(fmt.Errorf("keep auth: no oauth_token supplied; see https://accounts.google.com/EmbeddedSetup and copy the oauth_token cookie"))
			}
		}
		var err error
		masterToken, err = keepExchangeToken(ctx, email, token, personal.DeviceID(email))
		if err != nil {
			return fail(fmt.Errorf("keep source %s: %w", slug, err))
		}
	} else {
		masterToken = strings.TrimSpace(masterToken)
	}
	if err := keepVerifyMasterToken(ctx, email, masterToken, personal.DeviceID(email)); err != nil {
		return fail(fmt.Errorf("keep source %s: %w", slug, err))
	}

	if creds.Keep.Sources == nil {
		creds.Keep.Sources = map[string]config.KeepSourceCredentials{}
	}
	entry := creds.Keep.Sources[slug]
	entry.Token = masterToken
	entry.Email = email
	creds.Keep.Sources[slug] = entry
	if err := config.SaveCredentials(path, creds); err != nil {
		return fail(err)
	}
	return printKeepStored(opts, path, slug, email)
}

func promptOAuthToken(opts *options, source, email string) string {
	out := opts.out
	if opts.json {
		out = errWriter(opts)
	}
	st := newStyler(out, opts.disableColors, theme.For(theme.Concrete))
	_, _ = fmt.Fprintln(out, st.success(termtext.Line(fmt.Sprintf("Authorize Google Keep for source %q.", source))))
	_, _ = fmt.Fprintf(out, `
1. Open https://accounts.google.com/EmbeddedSetup and sign in as %s.
   The page may spin forever afterwards; that is expected. If this
   machine has no browser, open the link on another device.
2. Open DevTools (F12) -> Application -> Cookies -> https://accounts.google.com
3. Copy the oauth_token value (the whole cookie line works too).

`, termtext.Line(email))
	_, _ = fmt.Fprint(out, "Paste oauth_token: ")
	line, hidden, err := readSecretLine(stdin())
	if hidden {
		_, _ = fmt.Fprintln(out)
	}
	if err != nil && err != io.EOF {
		return ""
	}
	return normalizeOAuthToken(line)
}

// readSecretLine disables terminal echo when reading a secret from a TTY;
// piped or redirected input keeps working unchanged for scripts and CI.
func readSecretLine(r io.Reader) (line string, hidden bool, err error) {
	if f, ok := r.(*os.File); ok && isTTY(f) {
		data, err := term.ReadPassword(f.Fd())
		return string(data), true, err
	}
	line, err = bufio.NewReader(r).ReadString('\n')
	return line, false, err
}

// normalizeOAuthToken accepts the bare oauth_token value, an
// `oauth_token=...` pair, or a whole Cookie header pasted from DevTools.
func normalizeOAuthToken(raw string) string {
	token := strings.TrimSpace(raw)
	if token == "" {
		return ""
	}
	if len(token) >= 7 && strings.EqualFold(token[:7], "cookie:") {
		token = strings.TrimSpace(token[7:])
	}
	for _, field := range strings.Split(token, ";") {
		key, value, ok := strings.Cut(field, "=")
		if ok && strings.TrimSpace(key) == "oauth_token" {
			token = strings.TrimSpace(value)
			break
		}
	}
	return strings.Trim(token, `"'`)
}

func printKeepStored(opts *options, path, source, email string) error {
	if opts.json {
		return printJSON(opts.out, authView(path))
	}
	st := newStyler(opts.out, opts.disableColors, theme.For(theme.Concrete))
	_, _ = fmt.Fprintln(opts.out, st.success(termtext.Line(fmt.Sprintf("Keep master token for %s (%s) stored in %s.", source, email, path))))
	return nil
}
