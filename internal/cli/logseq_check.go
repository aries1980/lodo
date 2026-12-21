// The Logseq fail-early gate: every loop command that reads the graph
// (check/forecast/schedule/explain) probes each source before touching the
// calendar or the store, so a stopped app or wrong api_url fails here with
// an actionable hint instead of surfacing mid-read as a bare transport
// error (ADR 0002: Logseq must be running with the API server enabled).
// Refresh never reads the graph and auth never dials it, so neither calls
// this.
package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/aries1980/lodo/internal/config"
	"github.com/aries1980/lodo/internal/keep"
	"github.com/aries1980/lodo/internal/logseq"
	"github.com/aries1980/lodo/internal/redact"
	"github.com/aries1980/lodo/internal/run"
	"github.com/aries1980/lodo/internal/sqlite"
	"github.com/aries1980/lodo/internal/termtext"
	"github.com/aries1980/lodo/internal/theme"
)

// Probe schedule: the first Ping gets logseqProbeInitialTimeout and each
// retry doubles it, so a momentarily busy app (index re-build, GC pause)
// gets more chances while a truly dead one still fails fast. With the
// defaults (2s, 3 attempts) the timeouts are 2s → 4s → 8s and the worst
// case per source is ~14s, against the adapter's 30s single-call bound for
// real reads. Vars (not consts) so tests can shrink them against stub
// servers.
var (
	logseqProbeInitialTimeout = 2 * time.Second
	logseqProbeAttempts       = 3
)

// logseqProbeTimeoutForAttempt returns the timeout for the 0-indexed
// attempt: initial << attempt, i.e. 2s, 4s, 8s at the defaults.
// Growth is exponential by design: each retry allows twice as long,
// backing off aggressively from a struggling app.
func logseqProbeTimeoutForAttempt(attempt int) time.Duration {
	if attempt < 0 {
		attempt = 0
	}
	return logseqProbeInitialTimeout << attempt
}

// logseqProbeAttempt describes one failed probe that will be retried.
// It is the payload the gate hands to its notify callback so humans and
// JSON logs report the same facts.
type logseqProbeAttempt struct {
	Source      run.Source
	Attempt     int // 1-indexed attempt that just failed
	Attempts    int // total attempts planned for this source
	Timeout     time.Duration
	NextTimeout time.Duration
	Err         error
}

// checkLogseqAvailable pings every source in order. The first source that
// stays down through all its attempts aborts the run; later graphs are not
// probed so the error names one source to fix. Each attempt gets its own
// probe timeout from the logarithmic schedule, so one hung app cannot
// stall the gate past the schedule sum (times the graph count).
//
// Auth rejections fail immediately without retrying or notifying: a wrong
// token will not fix itself on a second attempt. A cancelled parent
// context also aborts without further attempts. notify, when non-nil, is
// called after each failed attempt that will be retried; tests pass nil.
func checkLogseqAvailable(ctx context.Context, sources []run.Source, notify func(logseqProbeAttempt)) error {
	for _, s := range sources {
		if s.Client == nil {
			continue
		}
		attempts := logseqProbeAttempts
		if attempts < 1 {
			attempts = 1
		}
		var lastErr error
		for attempt := 0; attempt < attempts; attempt++ {
			timeout := logseqProbeTimeoutForAttempt(attempt)
			probeCtx, cancel := context.WithTimeout(ctx, timeout)
			err := s.Client.Ping(probeCtx)
			cancel()
			if err == nil {
				lastErr = nil
				break
			}
			lastErr = err
			if s.Backend == sqlite.Backend || isLogseqAuthFailure(err) || ctx.Err() != nil {
				break
			}
			if attempt+1 < attempts && notify != nil {
				notify(logseqProbeAttempt{
					Source:      s,
					Attempt:     attempt + 1,
					Attempts:    attempts,
					Timeout:     timeout,
					NextTimeout: logseqProbeTimeoutForAttempt(attempt + 1),
					Err:         err,
				})
			}
		}
		if lastErr != nil {
			return logseqUnavailableError(s, lastErr, attempts)
		}
	}
	return nil
}

// makeLogseqProbeNotify reports each pending retry as a one-line note on
// stderr in text mode, or as a run.warn JSONL record in JSON mode (stdout
// stays machine-readable for --json).
func makeLogseqProbeNotify(opts *options, command string, th theme.Theme) func(logseqProbeAttempt) {
	st := newStyler(errWriter(opts), opts.disableColors, th)
	return func(a logseqProbeAttempt) {
		msg := logseqProbeRetryMessage(a)
		if !isJSONLog(opts) {
			_, _ = fmt.Fprintln(errWriter(opts), st.warning(termtext.Line(msg)))
		}
		attrs := map[string]any{
			"attempt":         a.Attempt,
			"attempts":        a.Attempts,
			"timeout_ms":      a.Timeout.Milliseconds(),
			"next_timeout_ms": a.NextTimeout.Milliseconds(),
			"error": redact.Secrets(
				strings.TrimSpace(a.Err.Error()),
				redact.EndpointParts(a.Source.APIURL)...,
			),
		}
		if a.Source.Name != "" {
			attrs["graph"] = a.Source.Name
		}
		event := "logseq.retry"
		if keepBackend(a.Source.Backend) {
			event = "keep.retry"
		}
		logRunWarn(opts, command, event, msg, attrs)
	}
}

// logseqProbeRetryMessage is the human retry note: which source, how long
// the failed attempt waited, which attempt it was, and what comes next.
// Endpoints stay out of diagnostics.
func logseqProbeRetryMessage(a logseqProbeAttempt) string {
	if keepBackend(a.Source.Backend) {
		where := "keep"
		if a.Source.Name != "" {
			where = fmt.Sprintf("keep source %q", a.Source.Name)
		}
		return fmt.Sprintf("%s: no answer after %s (attempt %d of %d); retrying with a %s timeout...",
			where, a.Timeout, a.Attempt, a.Attempts, a.NextTimeout)
	}
	if logseq.IsDBBackend(a.Source.Backend) {
		if a.Source.Name != "" {
			return fmt.Sprintf("logseq: no answer from graph %q (db) after %s (attempt %d of %d); retrying with a %s timeout...",
				a.Source.Name, a.Timeout, a.Attempt, a.Attempts, a.NextTimeout)
		}
		return fmt.Sprintf("logseq (db): no answer after %s (attempt %d of %d); retrying with a %s timeout...",
			a.Timeout, a.Attempt, a.Attempts, a.NextTimeout)
	}
	if a.Source.Name != "" {
		return fmt.Sprintf("logseq: no answer from graph %q after %s (attempt %d of %d); retrying with a %s timeout...",
			a.Source.Name, a.Timeout, a.Attempt, a.Attempts, a.NextTimeout)
	}
	return fmt.Sprintf("logseq: no answer after %s (attempt %d of %d); retrying with a %s timeout...",
		a.Timeout, a.Attempt, a.Attempts, a.NextTimeout)
}

// keepBackend reports whether the source is a Keep backend (any flavour).
func keepBackend(backend string) bool {
	return backend == keep.BackendWorkspace || backend == keep.BackendPersonal
}

// logseqUnavailableError wraps the last Ping failure with which source
// failed (graph in multi-graph mode), what the transport said, and the fix.
// Auth rejections name the token; everything else names the running app and
// api_url. Endpoint URLs and response bodies are never included. TLS trust
// failures already carry the scheme hint from the adapter and are preserved
// verbatim inside the cause. Timeout causes name the final attempt's budget
// and the attempt count.
func logseqUnavailableError(s run.Source, err error, attempts int) error {
	cause := strings.TrimSpace(err.Error())
	if s.Backend == sqlite.Backend {
		return sqliteUnavailableError(s, cause)
	}
	cause = redact.Secrets(cause, redact.EndpointParts(s.APIURL)...)
	if isLogseqTimeout(cause) {
		cause += fmt.Sprintf(" (timed out after %s, %d attempt(s))", logseqProbeTimeoutForAttempt(attempts-1), attempts)
	} else if attempts > 1 {
		cause += fmt.Sprintf(" (after %d attempt(s))", attempts)
	}
	if keepBackend(s.Backend) {
		return keepUnavailableError(s, err, cause)
	}
	flavour := ""
	if logseq.IsDBBackend(s.Backend) {
		flavour = " DB graph"
	}
	if isLogseqAuthFailure(err) {
		if s.Name != "" {
			return fmt.Errorf("graph %q: logseq%s denied access: %s; check logseq.token (Logseq Settings → Integrations), %s, or pass --logseq-token / --logseq-graph-token %s=TOKEN",
				s.Name, flavour, cause, config.EnvLogseqToken, s.Name)
		}
		return fmt.Errorf("logseq%s denied access: %s; check logseq.token (paste the Logseq API token from the app (Settings → Integrations), set %s, or pass --logseq-token)",
			flavour, cause, config.EnvLogseqToken)
	}
	if s.Name != "" {
		return fmt.Errorf("graph %q: logseq%s unavailable: %s; is Logseq%s running with the HTTP API enabled (Settings → Integrations)? check logseq.api_url and logseq.token",
			s.Name, flavour, cause, flavour)
	}
	return fmt.Errorf("logseq%s unavailable: %s; is Logseq%s running with the HTTP API enabled (Settings → Integrations)? check logseq.api_url and logseq.token",
		flavour, cause, flavour)
}

// keepUnavailableError wraps the last Ping failure for a Keep source:
// auth rejections name the token or the OAuth re-grant, everything else
// points at the sync setup docs. Endpoints and response bodies stay out.
func keepUnavailableError(s run.Source, err error, cause string) error {
	cause = redact.Secrets(cause, redact.EndpointParts(s.APIURL)...)
	where := "keep"
	if s.Name != "" {
		where = fmt.Sprintf("keep source %q", s.Name)
	}
	if isLogseqAuthFailure(err) {
		if s.Backend == keep.BackendPersonal {
			return fmt.Errorf("%s: keep denied access: %s; re-run `lodo auth keep --source %s --email <account>` or check %s / keep.sources.%s.token (personal setup, keep-integration.md)",
				where, cause, s.Name, config.KeepTokenEnvVar(s.Name), s.Name)
		}
		return fmt.Errorf("%s: keep denied access: %s; the keep-workspace backend needs the keep scope — re-run `lodo auth google` once, or check the Workspace admin's third-party app policy (keep-integration.md)",
			where, cause)
	}
	if s.Backend == keep.BackendPersonal {
		return fmt.Errorf("%s: keep unavailable: %s; check the account token and network, then see keep-integration.md (personal setup)",
			where, cause)
	}
	return fmt.Errorf("%s: keep unavailable: %s; the keep-workspace backend needs the OAuth grant and keep scope — re-run `lodo auth google`; see keep-integration.md",
		where, cause)
}

// sqliteUnavailableError names the SQLite source and database path without
// Logseq/network hints: a local database failure is fixed on this machine.
func sqliteUnavailableError(s run.Source, cause string) error {
	path := displaySQLitePath(s)
	where := fmt.Sprintf("sqlite source %q at %s", s.Name, path)
	if s.Name == "" {
		where = fmt.Sprintf("sqlite at %s", path)
	}
	return fmt.Errorf("%s: task database unavailable: %s; check sqlite.sources[].path and file permissions, or inspect it with `lodo sqlite db`", where, cause)
}

// displaySQLitePath names the local database path in diagnostics; sources
// built by hand in tests may carry none.
func displaySQLitePath(s run.Source) string {
	if strings.TrimSpace(s.APIURL) != "" {
		return s.APIURL
	}
	return "(unknown path)"
}

// isLogseqAuthFailure recognizes HTTP 401/403 and the denial messages,
// which a backend may also return with HTTP 500 or in a successful HTTP
// response. It covers the Logseq and Keep adapters alike.
func isLogseqAuthFailure(err error) bool {
	if apiErr, ok := errors.AsType[*logseq.APIError](err); ok &&
		(apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusForbidden) {
		return true
	}
	if apiErr, ok := errors.AsType[*keep.APIError](err); ok &&
		(apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusForbidden) {
		return true
	}
	lower := strings.ToLower(err.Error())
	for _, want := range []string{"access denied", "unauthorized", "forbidden"} {
		if strings.Contains(lower, want) {
			return true
		}
	}
	return false
}

// isLogseqTimeout reports a probe that hit the gate's own deadline: the
// transport surfaces context deadline exceeded (or a timeout) rather than
// a refusal.
func isLogseqTimeout(cause string) bool {
	lower := strings.ToLower(cause)
	return strings.Contains(lower, "deadline exceeded") || strings.Contains(lower, "timed out")
}
