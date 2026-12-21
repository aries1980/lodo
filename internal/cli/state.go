package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aries1980/lodo/internal/calendar"
	"github.com/aries1980/lodo/internal/i18n"
	"github.com/aries1980/lodo/internal/store"
	"github.com/aries1980/lodo/internal/termtext"
	"github.com/aries1980/lodo/internal/theme"
	"github.com/aries1980/lodo/internal/wire"
)

func newStateCmd(opts *options) *cobra.Command {
	state := &cobra.Command{
		Use:   "state",
		Short: i18n.T("Inspect, verify, and bind local SQLite scheduling state"),
	}

	var (
		verifyOverrides configOverrides
		bindOverrides   configOverrides
		bindYes         bool
		bindForce       bool
	)

	showCmd := &cobra.Command{
		Use:   "show",
		Short: i18n.T("Show the SQLite state path, bound write calendar, and row counts"),
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			opts.out = c.OutOrStdout()
			opts.errOut = c.ErrOrStderr()
			return runStateShow(opts)
		},
	}

	verifyCmd := &cobra.Command{
		Use:   "verify",
		Short: i18n.T("Verify local state against the configured Google write calendar"),
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			opts.out = c.OutOrStdout()
			opts.errOut = c.ErrOrStderr()
			return runStateVerify(c.Context(), opts, verifyOverrides)
		},
	}
	addCredentialOverrideFlags(verifyCmd, &verifyOverrides)

	bindCmd := &cobra.Command{
		Use:   "bind",
		Short: i18n.T("Verify and bind an unbound legacy SQLite state file to the write calendar"),
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			opts.out = c.OutOrStdout()
			opts.errOut = c.ErrOrStderr()
			return runStateBind(c.Context(), opts, bindOverrides, bindYes, bindForce)
		},
	}
	bindCmd.Flags().BoolVarP(&bindYes, "yes", "y", false, i18n.T("confirm binding an unbound state file without prompting"))
	bindCmd.Flags().BoolVar(&bindForce, "force", false, i18n.T("bind an unbound state file even if some stored bindings are absent from the calendar"))
	addCredentialOverrideFlags(bindCmd, &bindOverrides)

	state.AddCommand(showCmd, verifyCmd, bindCmd)
	return state
}

func runStateShow(opts *options) error {
	start := logRunStart(opts, "state show")
	st, err := openStore(opts)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = st.Close() }()

	sum, err := st.Summary()
	if err != nil {
		return fail(err)
	}
	status := "unbound"
	if sum.WriteCalendarID != "" {
		status = "bound"
	}
	view := stateView(sum, "", "", status, nil)
	if opts.json {
		if err := printJSON(opts.out, view); err != nil {
			return fail(err)
		}
	} else {
		renderStateText(opts.out, view, newStyler(opts.out, opts.disableColors, theme.For(theme.Concrete)))
	}
	logRunFinish(opts, "state show", start, map[string]any{
		"status":   status,
		"bindings": sum.Bindings,
	})
	return nil
}

func runStateVerify(ctx context.Context, opts *options, ov configOverrides) error {
	cmd, err := prepare(ctx, opts, ov, false, "state verify")
	if err != nil {
		return fail(err)
	}
	defer cmd.close()

	sum, err := cmd.store.Summary()
	if err != nil {
		return fail(err)
	}
	resolvedID, err := cmd.cal.ResolveWriteID(ctx)
	if err != nil {
		return fail(err)
	}
	checks, err := verifyStoreBindings(ctx, cmd.cal, cmd.store)
	if err != nil {
		return fail(err)
	}
	status := verifyStatus(sum, resolvedID)
	view := stateView(sum, cmd.cfg.Calendar.ID, resolvedID, status, checks)

	if opts.json {
		if err := printJSON(opts.out, view); err != nil {
			return fail(err)
		}
	} else {
		renderStateText(opts.out, view, cmd.style)
	}
	cmd.finish(map[string]any{
		"status":   status,
		"bindings": sum.Bindings,
	})

	switch status {
	case "mismatch":
		return fail(&store.CalendarMismatchError{Path: sum.Path, Bound: sum.WriteCalendarID, Resolved: resolvedID})
	case "unbound":
		return fail(&store.UnboundStateError{Summary: sum, Resolved: resolvedID})
	}
	return nil
}

func runStateBind(ctx context.Context, opts *options, ov configOverrides, yes, force bool) error {
	cmd, err := prepare(ctx, opts, ov, false, "state bind")
	if err != nil {
		return fail(err)
	}
	defer cmd.close()

	sum, err := cmd.store.Summary()
	if err != nil {
		return fail(err)
	}
	resolvedID, err := cmd.cal.ResolveWriteID(ctx)
	if err != nil {
		return fail(err)
	}
	if sum.WriteCalendarID != "" {
		if sum.WriteCalendarID != resolvedID {
			return fail(&store.CalendarMismatchError{Path: sum.Path, Bound: sum.WriteCalendarID, Resolved: resolvedID})
		}
		view := stateView(sum, cmd.cfg.Calendar.ID, resolvedID, "bound", nil)
		if opts.json {
			if err := printJSON(opts.out, view); err != nil {
				return fail(err)
			}
		} else {
			renderStateText(opts.out, view, cmd.style)
		}
		cmd.finish(map[string]any{"status": "bound", "bindings": sum.Bindings})
		return nil
	}

	checks, err := verifyStoreBindings(ctx, cmd.cal, cmd.store)
	if err != nil {
		return fail(err)
	}
	bad := invalidBindingChecks(checks)
	if bad > 0 && !force {
		return fail(fmt.Errorf(
			"state %s: %d of %d stored binding(s) could not be verified as managed events on %q; refusing to bind without --force (pass --state <path> for a separate calendar)",
			sum.Path, bad, len(checks), resolvedID,
		))
	}
	hasOtherData := sum.Snapshots > 0 || sum.Dispositions > 0 || sum.PendingDeletes > 0 || sum.Runs > 0
	if len(checks) == 0 && hasOtherData && !yes && !force {
		if !confirmBindState(sum, resolvedID, errWriter(opts), newStyler(errWriter(opts), opts.disableColors, cmd.theme)) {
			return fail(fmt.Errorf("state %s: binding declined; re-run with --yes or pass --state <path>", sum.Path))
		}
	}

	if err := cmd.store.BindWriteCalendar(resolvedID); err != nil {
		return fail(err)
	}
	sum.WriteCalendarID = resolvedID
	view := stateView(sum, cmd.cfg.Calendar.ID, resolvedID, "bound", checks)
	if opts.json {
		if err := printJSON(opts.out, view); err != nil {
			return fail(err)
		}
	} else {
		renderStateText(opts.out, view, cmd.style)
	}
	cmd.finish(map[string]any{"status": "bound", "bindings": sum.Bindings})
	return nil
}

func verifyStoreBindings(ctx context.Context, cal *calendar.MultiClient, st *store.Store) ([]wire.StateBindingCheck, error) {
	bindings, err := st.ListBindings()
	if err != nil {
		return nil, err
	}
	checks := make([]wire.StateBindingCheck, 0, len(bindings))
	for _, b := range bindings {
		ev, err := cal.Get(ctx, b.EventID)
		var status string
		switch {
		case err == nil && ev.Cancelled():
			status = "cancelled"
		case err == nil && !ev.Managed():
			status = "unmanaged"
		case err == nil:
			status = "valid"
		case isCalendarNotFound(err):
			status = "missing"
		default:
			return nil, fmt.Errorf("verify binding %s: %w", b.EventID, err)
		}
		checks = append(checks, wire.StateBindingCheck{
			TaskID:     b.TaskID,
			BlockIndex: b.BlockIndex,
			EventID:    b.EventID,
			Status:     status,
		})
	}
	return checks, nil
}

func invalidBindingChecks(checks []wire.StateBindingCheck) int {
	bad := 0
	for _, c := range checks {
		if c.Status != "valid" {
			bad++
		}
	}
	return bad
}

func verifyStatus(sum store.StateSummary, resolvedID string) string {
	if sum.WriteCalendarID != "" {
		if sum.WriteCalendarID == resolvedID {
			return "match"
		}
		return "mismatch"
	}
	if sum.Bindings > 0 || sum.Snapshots > 0 || sum.Dispositions > 0 || sum.PendingDeletes > 0 || sum.Runs > 0 {
		return "unbound"
	}
	return "match"
}

func confirmBindState(sum store.StateSummary, resolvedID string, errW io.Writer, st styler) bool {
	line := fmt.Sprintf("State %s has %d disposition(s), %d snapshot(s), %d run(s) and 0 bindings to verify against %q.",
		sum.Path, sum.Dispositions, sum.Snapshots, sum.Runs, resolvedID)
	prompt := fmt.Sprintf("Bind this state file to %q? [y/N] ", resolvedID)
	_, _ = fmt.Fprint(errW, st.bold(termtext.Line(line))+"\n"+termtext.Line(prompt))
	line, err := bufio.NewReader(stdin()).ReadString('\n')
	if err != nil && len(line) == 0 {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	}
	return false
}

func isCalendarNotFound(err error) bool {
	if code, ok := calendar.StatusCodeOf(err); ok {
		return code == http.StatusNotFound || code == http.StatusGone
	}
	var apiErr *calendar.APIError
	return errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusNotFound || apiErr.StatusCode == http.StatusGone)
}

func stateView(sum store.StateSummary, configuredID, resolvedID, status string, checks []wire.StateBindingCheck) wire.State {
	v := wire.State{
		SchemaVersion:    wire.StateVersion,
		Path:             sum.Path,
		WriteCalendarID:  sum.WriteCalendarID,
		ConfiguredID:     configuredID,
		ResolvedID:       resolvedID,
		Status:           status,
		Bindings:         sum.Bindings,
		Snapshots:        sum.Snapshots,
		Dispositions:     sum.Dispositions,
		PendingDeletes:   sum.PendingDeletes,
		Runs:             sum.Runs,
		VerifiedBindings: checks,
	}
	if sum.LastRun != nil {
		t := sum.LastRun.RecordedAt
		v.LastRunAt = &t
		v.LastRunCommand = sum.LastRun.Command
		v.LastRunCalendar = sum.LastRun.WriteCalendar
	}
	return v
}

func renderStateText(w io.Writer, v wire.State, st styler) {
	_, _ = fmt.Fprintln(w, st.header("State:"))
	_, _ = fmt.Fprintln(w, termtext.Line(fmt.Sprintf("  path: %s", v.Path)))
	bound := v.WriteCalendarID
	if bound == "" {
		bound = "(unbound)"
	}
	_, _ = fmt.Fprintln(w, termtext.Line(fmt.Sprintf("  bound_calendar: %s", bound)))
	if v.ResolvedID != "" {
		line := fmt.Sprintf("  target_calendar: %s (config %q)", v.ResolvedID, v.ConfiguredID)
		_, _ = fmt.Fprintln(w, termtext.Line(line))
	}
	_, _ = fmt.Fprintln(w, termtext.Line(fmt.Sprintf("  status: %s", v.Status)))
	_, _ = fmt.Fprintf(w, "  rows: %d binding(s), %d disposition(s), %d snapshot(s), %d pending_delete(s), %d run(s)\n",
		v.Bindings, v.Dispositions, v.Snapshots, v.PendingDeletes, v.Runs)
	if v.LastRunAt != nil {
		line := fmt.Sprintf("  last_run: %s %s (%s)", v.LastRunCommand, v.LastRunCalendar, v.LastRunAt.Format("2006-01-02 15:04:05Z07:00"))
		_, _ = fmt.Fprintln(w, termtext.Line(line))
	}
	if len(v.VerifiedBindings) > 0 {
		_, _ = fmt.Fprintln(w, st.bold("  verified_bindings:"))
		for _, c := range v.VerifiedBindings {
			line := fmt.Sprintf("    %s block %d (%s): %s", c.TaskID, c.BlockIndex, c.EventID, c.Status)
			_, _ = fmt.Fprintln(w, termtext.Line(line))
		}
	}
}
