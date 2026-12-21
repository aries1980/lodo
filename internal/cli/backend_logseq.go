package cli

import (
	"context"
	"fmt"

	"github.com/aries1980/lodo/internal/config"
	"github.com/aries1980/lodo/internal/logseq"
	"github.com/aries1980/lodo/internal/run"
)

func buildLogseqSources(_ context.Context, cfg config.Config, creds config.Credentials) ([]run.Source, error) {
	if cfg.Logseq.Insecure {
		return nil, config.ErrLogseqInsecure
	}
	credPath, err := config.DefaultCredentialsPath()
	if err != nil {
		return nil, fmt.Errorf("locate the credentials file: %w", err)
	}
	var sources []run.Source
	if len(cfg.Logseq.Graphs) == 0 {
		if cfg.Logseq.APIURL != "" {
			tok := creds.TokenForGraph("")
			if tok == "" {
				return nil, missingLogseqTokenError(credPath)
			}
			flavour := cfg.Logseq.FlavourForGraph("")
			hc, err := logseq.NewHTTPClient(cfg.Logseq.CAFileForGraph(""))
			if err != nil {
				return nil, err
			}
			client, err := logseq.NewClientForFlavour(cfg.Logseq.APIURL, tok, hc, flavour)
			if err != nil {
				return nil, err
			}
			sources = append(sources, run.Source{Client: client, APIURL: cfg.Logseq.APIURL, Backend: logseq.BackendForFlavour(flavour)})
		}
		return sources, nil
	}
	for _, g := range cfg.Logseq.Graphs {
		tok := creds.TokenForGraph(g.Name)
		if tok == "" {
			return nil, fmt.Errorf("graph %s: no Logseq token; set logseq.graphs.%s.token in %s or %s", g.Name, g.Name, credPath, config.GraphTokenEnvVar(g.Name))
		}
		flavour := cfg.Logseq.FlavourForGraph(g.Name)
		hc, err := logseq.NewHTTPClient(cfg.Logseq.CAFileForGraph(g.Name))
		if err != nil {
			return nil, fmt.Errorf("graph %s: %w", g.Name, err)
		}
		client, err := logseq.NewClientForFlavour(g.APIURL, tok, hc, flavour)
		if err != nil {
			return nil, fmt.Errorf("graph %s: %w", g.Name, err)
		}
		sources = append(sources, run.Source{
			Name:           g.Name,
			Client:         client,
			DefaultTimeMap: cfg.SourceDefault(g.Name),
			APIURL:         g.APIURL,
			Backend:        logseq.BackendForFlavour(flavour),
		})
	}
	return sources, nil
}

// missingLogseqTokenError names the credential file and the three ways to fill
// the token in.
func missingLogseqTokenError(credPath string) error {
	return fmt.Errorf("credentials file %s: logseq.token is empty; paste the Logseq API token from the app (Settings → Integrations), set %s, or pass --logseq-token", credPath, config.EnvLogseqToken)
}
