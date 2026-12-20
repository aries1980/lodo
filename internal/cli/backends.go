package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aries1980/lodo/internal/config"
	"github.com/aries1980/lodo/internal/run"
)

// backend is one task-backend integration registered with the CLI. Backend
// packages stay Cobra-free; this package owns their source construction and
// optional custom command groups (ADR 0028).
type backend struct {
	name         string
	buildSources func(ctx context.Context, cfg config.Config, creds config.Credentials) ([]run.Source, error)
	commandGroup func(opts *options) *cobra.Command
	commandNeeds map[string]needs
}

// registeredBackends is the ordered task-backend registry: Logseq graphs
// first, Keep note sets after, SQLite task databases last. The order is both
// source priority (canonical Time Maps come from the first source) and command
// registration order.
func registeredBackends() []backend {
	return []backend{
		{
			name:         "logseq",
			buildSources: buildLogseqSources,
		},
		{
			name:         "keep",
			buildSources: buildKeepSources,
		},
		{
			name:         "sqlite",
			buildSources: buildSQLiteSources,
			commandGroup: newSQLiteCmd,
			commandNeeds: map[string]needs{
				"sqlite db":     {},
				"sqlite vacuum": {},
			},
		},
	}
}

// lookupCommandNeeds finds a command's declared needs in the core table or a
// backend registration.
func lookupCommandNeeds(name string) (needs, bool) {
	if n, ok := commandNeeds[name]; ok {
		return n, true
	}
	for _, b := range registeredBackends() {
		if n, ok := b.commandNeeds[name]; ok {
			return n, true
		}
	}
	return needs{}, false
}

func hasTaskSource(cfg config.Config) bool {
	return strings.TrimSpace(cfg.Logseq.APIURL) != "" ||
		len(cfg.Logseq.Graphs) > 0 ||
		len(cfg.Keep.Sources) > 0 ||
		len(cfg.SQLite.Sources) > 0
}

// buildSources builds one run.Source per configured source through the
// registered backend builders, preserving backend order and assigning
// sequential Order indexes. If a later backend fails, clients already opened
// are closed.
func buildSources(ctx context.Context, cfg config.Config, creds config.Credentials) ([]run.Source, error) {
	if !hasTaskSource(cfg) {
		return nil, fmt.Errorf("no task source configured: set logseq.api_url, logseq.graphs, keep.sources, or sqlite.sources")
	}
	var sources []run.Source
	for _, b := range registeredBackends() {
		if b.buildSources == nil {
			continue
		}
		built, err := b.buildSources(ctx, cfg, creds)
		if err != nil {
			closeSourceClients(sources)
			return nil, err
		}
		sources = append(sources, built...)
	}
	for i := range sources {
		sources[i].Order = i
	}
	return sources, nil
}

func closeSourceClients(sources []run.Source) {
	for _, s := range sources {
		if s.Client == nil {
			continue
		}
		if closer, ok := s.Client.(io.Closer); ok {
			_ = closer.Close()
		}
	}
}
