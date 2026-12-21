package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/aries1980/lodo/internal/config"
	"github.com/aries1980/lodo/internal/i18n"
	"github.com/aries1980/lodo/internal/termtext"
	"github.com/aries1980/lodo/internal/theme"
)

const (
	codeOK    = 0
	codeError = 1
	// codeValidation is exit 2: validation failures under --strict (cli.md).
	codeValidation = 2
)

type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string { return e.err.Error() }

func (e *exitError) Unwrap() error { return e.err }

// fail is the operational exit (code 1) every handler returns for an error.
func fail(err error) error { return &exitError{code: codeError, err: err} }

// failCode is a handler's exit with an explicit code, e.g. codeValidation.
func failCode(code int, err error) error { return &exitError{code: code, err: err} }

type options struct {
	json          bool
	verbose       bool
	config        string
	state         string
	logFormat     string
	disableColors bool
	lang          string

	// out receives command output; Run wires in the process stdout.
	out io.Writer
	// errOut receives prompts and operational notes; Run wires in the
	// process stderr, so --json stdout stays machine-readable.
	errOut io.Writer

	// now is the scheduling clock; nil means time.Now. --now (and its
	// LODO_NOW default) pins it.
	now func() time.Time
	// nowValue is --now's raw value, parsed once before any command runs.
	nowValue string
}

// Run builds the command tree, executes it, and returns the process exit code.
// It owns the run's option state and reports execution failures to stderr using
// the resolved log format/color settings.
func Run(args []string, stdout, stderr io.Writer) int {
	opts := &options{}
	i18n.SetLang(i18n.ResolveLang(langFlagFromArgs(args)))
	root := newRootCmd(opts)
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := root.ExecuteContext(ctx); err != nil {
		if resolveLogFormat(opts.logFormat) == "json" {
			cmd, _, _ := root.Find(args)
			name := ""
			if cmd != nil && cmd.Name() != "" && cmd.Name() != "lodo" {
				name = cmd.Name()
			}
			code := codeError
			if ee, ok := errors.AsType[*exitError](err); ok {
				code = ee.code
			}
			logRunError(stderr, opts.verbose, name, err.Error(), code, nil)
		} else {
			st := newStyler(stderr, opts.disableColors, theme.For(theme.Concrete))
			_, _ = fmt.Fprintln(stderr, st.danger("lodo:")+" "+termtext.Line(err.Error()))
		}

		if ee, ok := errors.AsType[*exitError](err); ok {
			return ee.code
		}

		return codeError
	}

	return codeOK
}

func newRootCmd(opts *options) *cobra.Command {

	root := &cobra.Command{
		Use:           "lodo",
		Short:         i18n.T("Schedule Logseq tasks onto one Google Calendar"),
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		PersistentPreRunE: func(*cobra.Command, []string) error {
			return opts.resolveNow()
		},
		RunE: func(c *cobra.Command, _ []string) error {
			opts.out = c.OutOrStdout()
			opts.errOut = c.ErrOrStderr()
			if opts.json {
				return c.Help()
			}
			if !ttyCheck() {
				return c.Help()
			}
			return runTUI(c.Context(), opts, configOverrides{})
		},
	}
	root.PersistentFlags().BoolVar(&opts.json, "json", false, i18n.T("machine-readable output"))
	root.PersistentFlags().BoolVar(&opts.verbose, "verbose", false, i18n.T("show placement reasoning (full detail: lodo explain <task-id>)"))
	root.PersistentFlags().StringVar(&opts.config, "config", "", i18n.T("config file (default: $XDG_CONFIG_HOME/lodo/config.yaml)"))
	root.PersistentFlags().StringVar(&opts.state, "state", "", i18n.T("SQLite state file (default: $XDG_STATE_HOME/lodo/lodo.db; also LODO_STATE)"))
	root.PersistentFlags().StringVar(&opts.logFormat, "log-format", logFormatDefault(), i18n.T("diagnostic log format: auto|text|json (auto is text; json is JSONL on stderr for CI/cron)"))
	root.PersistentFlags().BoolVar(&opts.disableColors, "disable-colors", false, i18n.T("disable colors in human-readable output (also NO_COLOR, TERM=dumb, non-TTY)"))
	root.PersistentFlags().StringVar(&opts.lang, "lang", "", i18n.T("select language (also LODO_LANG, LANG, LC_ALL, LC_MESSAGES)"))
	root.PersistentFlags().StringVar(&opts.nowValue, "now", nowDefault(), i18n.T("pin the scheduling clock to an RFC3339 instant (testing aid; also LODO_NOW)"))
	_ = root.PersistentFlags().MarkHidden("now")

	root.AddCommand(
		newCheckCmd(opts),
		newForecastCmd(opts),
		newScheduleCmd(opts),
		newRefreshCmd(opts),
		newExplainCmd(opts),
		newStateCmd(opts),
		newAuthCmd(opts),
	)
	for _, b := range registeredBackends() {
		if b.commandGroup == nil {
			continue
		}
		if cmd := b.commandGroup(opts); cmd != nil {
			root.AddCommand(cmd)
		}
	}

	return root
}

func newCheckCmd(opts *options) *cobra.Command {
	var (
		strict    bool
		yes       bool
		overrides configOverrides
	)

	cmd := &cobra.Command{
		Use:   "check",
		Short: i18n.T("Validate the graph and local state; prompts before any write"),
		RunE: func(c *cobra.Command, _ []string) error {
			opts.out = c.OutOrStdout()
			opts.errOut = c.ErrOrStderr()
			return runCheck(c.Context(), opts, overrides, strict, yes)
		},
	}
	cmd.Flags().BoolVar(&strict, "strict", false, i18n.T("treat reported problems as a non-zero exit"))
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, i18n.T("answer yes to prompts (create a missing Time Maps page without asking)"))
	addCredentialOverrideFlags(cmd, &overrides)

	return cmd
}

func newForecastCmd(opts *options) *cobra.Command {
	var (
		yes       bool
		overrides configOverrides
	)

	cmd := &cobra.Command{
		Use:   "forecast",
		Short: i18n.T("Print the Schedule that would be written; a dry run"),
		RunE: func(c *cobra.Command, _ []string) error {
			opts.out = c.OutOrStdout()
			opts.errOut = c.ErrOrStderr()
			return runForecast(c.Context(), opts, overrides, opts.verbose, yes, false)
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, i18n.T("answer yes to prompts (create a missing Time Maps page without asking)"))
	addSchedulingOverrideFlags(cmd, &overrides)
	addCredentialOverrideFlags(cmd, &overrides)

	return cmd
}

func newScheduleCmd(opts *options) *cobra.Command {
	var (
		dryRun    bool
		strict    bool
		yes       bool
		overrides configOverrides
	)

	cmd := &cobra.Command{
		Use:   "schedule",
		Short: i18n.T("Reconcile, compute the Schedule and write it to the Calendar"),
		RunE: func(c *cobra.Command, _ []string) error {
			opts.out = c.OutOrStdout()
			opts.errOut = c.ErrOrStderr()
			return runSchedule(c.Context(), opts, overrides, dryRun, strict, opts.verbose, yes)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, i18n.T("same as forecast"))
	cmd.Flags().BoolVar(&strict, "strict", false, i18n.T("treat reported problems as a non-zero exit"))
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, i18n.T("answer yes to prompts (create a missing Time Maps page without asking)"))
	addSchedulingOverrideFlags(cmd, &overrides)
	addCredentialOverrideFlags(cmd, &overrides)

	return cmd
}

func newRefreshCmd(opts *options) *cobra.Command {
	var overrides configOverrides

	cmd := &cobra.Command{
		Use:   "refresh",
		Short: i18n.T("Fold calendar edits into local state without recomputing"),
		RunE: func(c *cobra.Command, _ []string) error {
			opts.out = c.OutOrStdout()
			opts.errOut = c.ErrOrStderr()
			return runRefresh(c.Context(), opts, overrides)
		},
	}
	cmd.Flags().StringArrayVar(&overrides.readCalendars, "read-calendar", nil, i18n.T("shared calendar to read for busy time; repeatable, replaces config read_calendars for one run"))
	addCredentialOverrideFlags(cmd, &overrides)

	return cmd
}

func newExplainCmd(opts *options) *cobra.Command {
	var (
		yes       bool
		overrides configOverrides
	)

	cmd := &cobra.Command{
		Use:   "explain <task-id|uuid|query>",
		Short: i18n.T("Explain why a task was placed, moved, left short, or blocked (read-only)"),
		Args:  cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			opts.out = c.OutOrStdout()
			opts.errOut = c.ErrOrStderr()
			return runExplain(c.Context(), opts, overrides, args[0], yes)
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, i18n.T("answer yes to prompts (create a missing Time Maps page without asking)"))
	addSchedulingOverrideFlags(cmd, &overrides)
	addCredentialOverrideFlags(cmd, &overrides)

	return cmd
}

func newAuthCmd(opts *options) *cobra.Command {
	var (
		noBrowser  bool
		keepScope  bool
		overrides  configOverrides
		keepSource string
		keepEmail  string
		keepMaster string
		keepOAuth  string
	)

	auth := &cobra.Command{
		Use:   "auth",
		Short: i18n.T("Manage provider credentials"),
	}
	cmd := &cobra.Command{
		Use:   "google",
		Short: i18n.T("Run the loopback OAuth flow and store the refresh token"),
		Long:  i18n.T(authGoogleLong),
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			opts.out = c.OutOrStdout()
			opts.errOut = c.ErrOrStderr()
			return runAuthGoogle(c.Context(), opts, overrides, noBrowser, keepScope)
		},
	}
	cmd.Flags().BoolVar(&noBrowser, "no-launch-browser", false,
		i18n.T("headless machines: finish the grant on another device and paste the redirect back here"))
	cmd.Flags().BoolVar(&keepScope, "keep-scope", false,
		i18n.T("also request the Google Keep scope for the experimental keep-workspace backend"))
	cmd.Flags().StringVar(&overrides.googleClientID, "google-client-id", "", i18n.T("Google OAuth client_id for one run (overrides file and env)"))
	cmd.Flags().StringVar(&overrides.googleClientSecret, "google-client-secret", "", i18n.T("Google OAuth client_secret for one run (overrides file and env)"))
	cmd.Flags().StringVar(&overrides.googleRefreshToken, "google-refresh-token", "", i18n.T("store this refresh token directly without running the browser flow"))
	auth.AddCommand(cmd)

	keepCmd := &cobra.Command{
		Use:   "keep",
		Short: i18n.T("Store a personal Google Keep account's master token"),
		Long:  i18n.T(authKeepLong),
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			opts.out = c.OutOrStdout()
			opts.errOut = c.ErrOrStderr()
			return runAuthKeep(c.Context(), opts, keepSource, keepEmail, keepMaster, keepOAuth)
		},
	}
	keepCmd.Flags().StringVar(&keepSource, "source", "", i18n.T("Keep source name from keep.sources[] (e.g. personal)"))
	keepCmd.Flags().StringVar(&keepEmail, "email", "", i18n.T("Google account for this source (also LODO_KEEP_EMAIL_<SOURCE>)"))
	keepCmd.Flags().StringVar(&keepMaster, "master-token", "", i18n.T("automation: store this master token directly instead of using the hidden oauth_token prompt"))
	keepCmd.Flags().StringVar(&keepOAuth, "oauth-token", "", i18n.T("automation: browser accounts.google.com oauth_token cookie (value or whole cookie line) to exchange; prefer the hidden prompt"))
	auth.AddCommand(keepCmd)

	return auth
}

type configOverrides struct {
	windowDays    int
	timezone      string
	readCalendars []string

	logseqToken        string
	logseqGraphTokens  []string
	keepToken          string
	keepSourceTokens   []string
	googleClientID     string
	googleClientSecret string
	googleRefreshToken string
}

// credentialOverrides maps the CLI flag values onto config.CredentialOverrides.
func (o configOverrides) credentialOverrides() config.CredentialOverrides {
	return config.CredentialOverrides{
		LogseqToken:        o.logseqToken,
		LogseqGraphTokens:  parseGraphTokens(o.logseqGraphTokens),
		KeepToken:          o.keepToken,
		KeepSourceTokens:   parseGraphTokens(o.keepSourceTokens),
		GoogleClientID:     o.googleClientID,
		GoogleClientSecret: o.googleClientSecret,
		GoogleRefreshToken: o.googleRefreshToken,
	}
}

// parseGraphTokens parses repeatable NAME=TOKEN entries (for
// --logseq-graph-token) into a name-keyed map. Malformed, empty-name, or
// empty-token entries are ignored so a typo cannot silently become a token;
// callers that need visibility into skips should add explicit diagnostics.
func parseGraphTokens(in []string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := map[string]string{}
	for _, e := range in {
		name, tok, ok := strings.Cut(e, "=")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		tok = strings.TrimSpace(tok)
		if name == "" || tok == "" {
			continue
		}
		out[name] = tok
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func addCredentialOverrideFlags(cmd *cobra.Command, overrides *configOverrides) {
	cmd.Flags().StringVar(&overrides.logseqToken, "logseq-token", "", i18n.T("Logseq API token for one run (overrides file and env)"))
	cmd.Flags().StringArrayVar(&overrides.logseqGraphTokens, "logseq-graph-token", nil, i18n.T("per-graph Logseq token NAME=TOKEN; repeatable, overrides file and env for that graph"))
	cmd.Flags().StringVar(&overrides.keepToken, "keep-token", "", i18n.T("unofficial Keep sync token for one run (overrides file and env)"))
	cmd.Flags().StringArrayVar(&overrides.keepSourceTokens, "keep-source-token", nil, i18n.T("per-source Keep token NAME=TOKEN; repeatable, overrides file and env for that source"))
	cmd.Flags().StringVar(&overrides.googleClientID, "google-client-id", "", i18n.T("Google OAuth client_id for one run (overrides file and env)"))
	cmd.Flags().StringVar(&overrides.googleClientSecret, "google-client-secret", "", i18n.T("Google OAuth client_secret for one run (overrides file and env)"))
	cmd.Flags().StringVar(&overrides.googleRefreshToken, "google-refresh-token", "", i18n.T("Google refresh token for one run (overrides file and env)"))
}

func addSchedulingOverrideFlags(cmd *cobra.Command, overrides *configOverrides) {
	cmd.Flags().IntVar(&overrides.windowDays, "window-days", 0, i18n.T("override scheduling.window_days for one run"))
	cmd.Flags().StringVar(&overrides.timezone, "timezone", "", i18n.T("override scheduling.timezone for one run"))
	cmd.Flags().StringArrayVar(&overrides.readCalendars, "read-calendar", nil, i18n.T("shared calendar to read for busy time; repeatable, replaces config read_calendars for one run"))
}

// langFlagFromArgs pre-scans raw args for --lang so the language is set
// before Cobra builds help text. Supports --lang en-GB and --lang=en-GB.
func langFlagFromArgs(args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--lang" && i+1 < len(args) {
			return args[i+1]
		}
		if v, ok := strings.CutPrefix(a, "--lang="); ok {
			return v
		}
		if a == "--" {
			break
		}
	}
	return ""
}

// authKeepLong is the en-US source for `lodo auth keep --help`.
const authKeepLong = `Store one personal Google Keep account's master token.

Keep has no official API for personal @gmail.com accounts. Lodo uses the
same private mobile sync protocol as gkeepapi, which authenticates with a
long-lived master token. The token grants full access to the account, so
store it like a password: credentials.json is written 0600 and Lodo never
prints it.

The default flow exchanges a browser oauth_token cookie:

  1. Open https://accounts.google.com/EmbeddedSetup and sign in as the
     account.
  2. DevTools -> Application -> Cookies -> https://accounts.google.com
  3. Copy the oauth_token cookie value and paste it when prompted.

The prompt hides typed input on a terminal; piped input still works for
scripts. Prefer the prompt: --oauth-token and --master-token can appear in
shell history and process listings, so use them only for automation.
Repeat for every account, with a distinct source name and email:

  lodo auth keep --source personal --email me@gmail.com
  lodo auth keep --source family   --email family@gmail.com

Then configure each source in config.yaml with the same name and email,
backend keep-personal, and run ` + "`lodo check`" + ` to verify. A revoked or
expired master token fails closed with the command to re-run.`

// authGoogleLong is the en-US source for `lodo auth google --help`.
// It stays a constant so the PO msgid never drifts from the code.
const authGoogleLong = `Store Google's refresh token for ` + "`lodo forecast` and `lodo schedule`" + `, one time.

Before running, create an OAuth client in the Google Cloud console (a
"Desktop app" is the dependable type; its redirect URI is http://127.0.0.1/)
and put client_id and client_secret in credentials.json beside the Logseq
token (or set LODO_GOOGLE_CLIENT_ID and LODO_GOOGLE_CLIENT_SECRET):

  {"google": {"client_id": "…", "client_secret": "…"}}

Prefer those over --google-client-secret on the command line, which can
appear in shell history and process listings. Run the browser flow below
to mint the refresh token; --google-refresh-token with the pair is only
for automation (or set LODO_GOOGLE_REFRESH_TOKEN to skip the file at
runtime entirely).

The flow binds a loopback listener, raises the authorization URL
(calendar.events scope, offline access and a re-consent, so the grant is a
refresh token that survives a revocation) and accepts exactly one
redirect. On a machine that opens a browser, xdg-open takes the URL and
the flow waits; print the URL instead with --verbose.

The grant asks only for Calendar access by default. The experimental
keep-workspace backend needs the official Keep scope too: pass
--keep-scope when authorizing to add it (the callback's state must match
this run for success and error redirects; a bare authorization code
still works for headless paste-back).

Google's login is one system for personal Gmail and Google Workspace
accounts: approve with the account whose calendar Lodo should use, and
calendar.id names the one calendar inside it. A Workspace admin's
third-party app policy must allow your own client (the unverified-app
page is normal for a personal client_id), and the Calendar API must be
enabled in the project that owns it.

On a machine with no browser to open — a cloud VM — pass
--no-launch-browser: the URL is printed to finish on any device, and the
redirect address Google then shows (which will not load off the machine)
is pasted back here on one line to exchange; the bare authorization code
works too. The same listener still completes an SSH-tunnelled redirect.
Run the command again after a revocation. Missing client credentials exit
1 with a hint; there are no interactive prompts about them.`
