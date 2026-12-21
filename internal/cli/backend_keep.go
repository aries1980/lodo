package cli

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"golang.org/x/oauth2"

	"github.com/aries1980/lodo/internal/config"
	"github.com/aries1980/lodo/internal/gauth"
	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/keep"
	"github.com/aries1980/lodo/internal/keep/personal"
	"github.com/aries1980/lodo/internal/keep/workspace"
	"github.com/aries1980/lodo/internal/run"
)

func buildKeepSources(ctx context.Context, cfg config.Config, creds config.Credentials) ([]run.Source, error) {
	var sources []run.Source
	for _, s := range cfg.Keep.Sources {
		client, endpoint, err := buildKeepClient(ctx, cfg, creds, s)
		if err != nil {
			return nil, err
		}
		sources = append(sources, run.Source{
			Name:           s.Name,
			Client:         client,
			DefaultTimeMap: cfg.SourceDefault(s.Name),
			APIURL:         endpoint,
			Backend:        s.Backend,
		})
	}
	return sources, nil
}

// buildKeepClient constructs one Keep adapter from the source's backend:
// official over the OAuth grant (keep scope), unofficial over the sync
// token. The returned endpoint names the source in diagnostics.
func buildKeepClient(ctx context.Context, cfg config.Config, creds config.Credentials, s config.KeepSource) (graph.Client, string, error) {
	credPath, err := config.DefaultCredentialsPath()
	if err != nil {
		return nil, "", fmt.Errorf("locate the credentials file: %w", err)
	}
	switch s.Backend {
	case keep.BackendWorkspace:
		g, err := creds.GoogleAuth()
		if err != nil {
			return nil, "", fmt.Errorf("keep source %s: %w; the keep-workspace backend needs the keep scope — re-run `lodo auth google` once", s.Name, err)
		}
		src, err := gauth.TokenSourceWithScopes(ctx, googleEndpoint, g, gauth.KeepScope)
		if err != nil {
			return nil, "", fmt.Errorf("keep source %s: %w", s.Name, err)
		}
		hc := oauth2Client(ctx, src)
		client, err := workspace.NewClient(hc, workspace.KeepBase, s.Label)
		if err != nil {
			return nil, "", fmt.Errorf("keep source %s: %w", s.Name, err)
		}
		return client, workspace.KeepBase, nil
	case keep.BackendPersonal:
		tok := creds.TokenForKeepSource(s.Name)
		if tok == "" {
			return nil, "", fmt.Errorf("keep source %s: no master token; run `lodo auth keep --source %s --email <account>`, or set keep.sources.%s.token in %s / %s", s.Name, s.Name, s.Name, credPath, config.KeepTokenEnvVar(s.Name))
		}
		email := strings.TrimSpace(s.Email)
		if email == "" {
			email = creds.EmailForKeepSource(s.Name)
		}
		if email == "" {
			return nil, "", fmt.Errorf("keep source %s: no account email; set keep.sources.%s.email, run `lodo auth keep --source %s --email <account>`, or set %s", s.Name, s.Name, s.Name, config.KeepEmailEnvVar(s.Name))
		}
		trustedOrigins, err := creds.KeepTrustedOrigins()
		if err != nil {
			return nil, "", fmt.Errorf("keep source %s: %w", s.Name, err)
		}
		syncURL := cfg.Keep.SyncURL
		authURL := cfg.Keep.AuthURL
		client, err := personal.NewClient(personal.Options{
			Email:          email,
			MasterToken:    tok,
			BaseURL:        syncURL,
			AuthURL:        authURL,
			TrustedOrigins: trustedOrigins,
			Label:          s.Label,
			TimeMapsPage:   cfg.Logseq.PrimaryTimeMapsPage(),
		})
		if err != nil {
			return nil, "", fmt.Errorf("keep source %s: %w", s.Name, err)
		}
		endpoint := syncURL
		if endpoint == "" {
			endpoint = personal.MobileBase
		}
		return client, endpoint, nil
	default:
		return nil, "", fmt.Errorf("keep source %s: backend %q: want %q or %q", s.Name, s.Backend, keep.BackendWorkspace, keep.BackendPersonal)
	}
}

// oauth2Client wraps an OAuth token source in an HTTP client with the
// Keep adapter's per-call ceiling, like the Calendar client, and refuses
// cross-origin or downgrade redirects.
func oauth2Client(ctx context.Context, src oauth2.TokenSource) *http.Client {
	hc := oauth2.NewClient(ctx, src)
	hc.Timeout = workspace.DefaultTimeout
	return keep.GuardRedirects(hc)
}
