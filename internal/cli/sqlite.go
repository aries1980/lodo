package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aries1980/lodo/internal/config"
	"github.com/aries1980/lodo/internal/i18n"
	"github.com/aries1980/lodo/internal/parse"
	"github.com/aries1980/lodo/internal/run"
	"github.com/aries1980/lodo/internal/sqlite"
	"github.com/aries1980/lodo/internal/wire"
)

func buildSQLiteSources(_ context.Context, cfg config.Config, _ config.Credentials) ([]run.Source, error) {
	var sources []run.Source
	for _, s := range cfg.SQLite.Sources {
		client, err := sqlite.Open(s.Path)
		if err != nil {
			closeSourceClients(sources)
			return nil, fmt.Errorf("sqlite source %s: %w", s.Name, err)
		}
		sources = append(sources, run.Source{
			Name:           s.Name,
			Client:         client,
			DefaultTimeMap: cfg.SourceDefault(s.Name),
			APIURL:         s.Path,
			Backend:        sqlite.Backend,
		})
	}
	return sources, nil
}

func newSQLiteCmd(opts *options) *cobra.Command {
	sqliteCmd := &cobra.Command{
		Use:   "sqlite",
		Short: i18n.T("Inspect and maintain SQLite task databases"),
	}

	dbCmd := &cobra.Command{
		Use:   "db [source]",
		Short: i18n.T("Open the configured SQLite task database in an interactive sqlite3 shell"),
		Args:  cobra.MaximumNArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			opts.out = c.OutOrStdout()
			opts.errOut = c.ErrOrStderr()
			source := ""
			if len(args) > 0 {
				source = args[0]
			}
			return runSQLiteDB(c.Context(), opts, configOverrides{}, source)
		},
	}

	vacuumCmd := &cobra.Command{
		Use:   "vacuum [source]",
		Short: i18n.T("Compact configured SQLite task databases and report size changes"),
		Args:  cobra.MaximumNArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			opts.out = c.OutOrStdout()
			opts.errOut = c.ErrOrStderr()
			source := ""
			if len(args) > 0 {
				source = args[0]
			}
			return runSQLiteVacuum(c.Context(), opts, configOverrides{}, source)
		},
	}

	sqliteCmd.AddCommand(dbCmd, vacuumCmd)
	return sqliteCmd
}

func runSQLiteDB(ctx context.Context, opts *options, ov configOverrides, source string) error {
	if opts.json {
		return fail(errors.New("lodo sqlite db: --json is not supported: the command runs an interactive sqlite3 shell"))
	}
	cmd, err := prepare(ctx, opts, ov, false, "sqlite db")
	if err != nil {
		return fail(err)
	}
	defer cmd.close()

	src, err := selectSQLiteDBSource(cmd.cfg, source)
	if err != nil {
		return fail(err)
	}
	client, err := sqlite.Open(src.Path)
	if err != nil {
		return fail(fmt.Errorf("sqlite source %s: %w", src.Name, err))
	}
	if err := client.Close(); err != nil {
		return fail(fmt.Errorf("sqlite source %s: close %s: %w", src.Name, src.Path, err))
	}
	bin, err := lookPathSQLite3("sqlite3")
	if err != nil {
		return fail(fmt.Errorf("sqlite source %s: sqlite3 binary not found in PATH; install sqlite3 to inspect %s", src.Name, src.Path))
	}
	if err := runSQLiteShell(bin, src.Path, stdin(), opts.out, opts.errOut); err != nil {
		return fail(fmt.Errorf("sqlite3 %s: %w", src.Path, err))
	}
	cmd.finish(map[string]any{"source": src.Name})
	return nil
}

func runSQLiteVacuum(ctx context.Context, opts *options, ov configOverrides, source string) error {
	cmd, err := prepare(ctx, opts, ov, false, "sqlite vacuum")
	if err != nil {
		return fail(err)
	}
	defer cmd.close()

	targets, err := selectSQLiteVacuumSources(cmd.cfg, source)
	if err != nil {
		return fail(err)
	}
	results := make([]wire.SQLiteVacuumResult, 0, len(targets))
	for _, src := range targets {
		res, err := sqlite.Vacuum(ctx, src.Path)
		if err != nil {
			return fail(fmt.Errorf("sqlite source %s: %w", src.Name, err))
		}
		results = append(results, wire.SQLiteVacuumResult{
			Name:        src.Name,
			Path:        src.Path,
			BeforeBytes: res.BeforeBytes,
			AfterBytes:  res.AfterBytes,
		})
	}
	view := sqliteVacuumView(results)
	if opts.json {
		if err := printJSON(opts.out, view); err != nil {
			return fail(err)
		}
	} else {
		renderSQLiteVacuumText(opts.out, view, cmd.style)
	}
	cmd.finish(map[string]any{"sources": len(results)})
	return nil
}

func sqliteSourceNames(cfg config.Config) []string {
	names := make([]string, 0, len(cfg.SQLite.Sources))
	for _, s := range cfg.SQLite.Sources {
		names = append(names, s.Name)
	}
	return names
}

func findSQLiteSource(cfg config.Config, name string) (config.SQLiteSource, error) {
	if len(cfg.SQLite.Sources) == 0 {
		return config.SQLiteSource{}, errors.New("no SQLite task sources configured: add sqlite.sources to config.yaml")
	}
	want := parse.Slugify(name)
	for _, s := range cfg.SQLite.Sources {
		if parse.Slugify(s.Name) == want {
			return s, nil
		}
	}
	return config.SQLiteSource{}, fmt.Errorf("unknown SQLite source %q; configured: %s", name, strings.Join(sqliteSourceNames(cfg), ", "))
}

func selectSQLiteDBSource(cfg config.Config, name string) (config.SQLiteSource, error) {
	if len(cfg.SQLite.Sources) == 0 {
		return config.SQLiteSource{}, errors.New("no SQLite task sources configured: add sqlite.sources to config.yaml")
	}
	if strings.TrimSpace(name) != "" {
		return findSQLiteSource(cfg, name)
	}
	if len(cfg.SQLite.Sources) == 1 {
		return cfg.SQLite.Sources[0], nil
	}
	return config.SQLiteSource{}, fmt.Errorf("multiple SQLite sources configured (%s); pass a source name: lodo sqlite db <source>", strings.Join(sqliteSourceNames(cfg), ", "))
}

func selectSQLiteVacuumSources(cfg config.Config, name string) ([]config.SQLiteSource, error) {
	if strings.TrimSpace(name) != "" {
		src, err := findSQLiteSource(cfg, name)
		if err != nil {
			return nil, err
		}
		return []config.SQLiteSource{src}, nil
	}
	if len(cfg.SQLite.Sources) == 0 {
		return nil, errors.New("no SQLite task sources configured: add sqlite.sources to config.yaml")
	}
	return cfg.SQLite.Sources, nil
}

// lookPathSQLite3 locates the sqlite3 binary; a var so tests can stub it.
var lookPathSQLite3 = exec.LookPath

// runSQLiteShell is the interactive shell launcher, a var so tests can stub
// it without a real sqlite3 binary.
var runSQLiteShell = func(bin, dbPath string, in io.Reader, out, errOut io.Writer) error {
	cmd := exec.Command(bin, dbPath)
	cmd.Stdin = in
	cmd.Stdout = out
	cmd.Stderr = errOut
	return cmd.Run()
}
