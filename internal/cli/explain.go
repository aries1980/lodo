package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/aries1980/lodo/internal/config"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/norm"
	"github.com/aries1980/lodo/internal/planner"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
	"github.com/aries1980/lodo/internal/termtext"
	"github.com/aries1980/lodo/internal/wire"
)

// runExplain is read-only except for the one allowed graph write: creating a
// missing Time Maps page only on confirmation (ADR 0015), like check/forecast.
// It uses the same reconcile + planner logic as check/schedule (calendar busy
// time and stored dispositions when available; degrades like check without
// calendar), so the explanation reflects actual decisions, not an approximation.
func runExplain(ctx context.Context, opts *options, ov configOverrides, query string, yes bool) error {
	cmd, err := prepare(ctx, opts, ov, yes, "explain")
	if err != nil {
		return fail(err)
	}
	defer cmd.close()

	outcome, err := cmd.checkOutcome(ctx)
	if err != nil {
		return fail(err)
	}
	now := cmd.now

	task, matches, err := findTask(outcome.Tasks, query)
	if err != nil {
		return fail(err)
	}
	if task == nil {
		msg := fmt.Sprintf("no task matches %q", query)
		if len(matches) > 0 {
			msg = fmt.Sprintf("ambiguous query %q; matches: %s", query, formatTaskMatches(matches))
		}
		if opts.json {
			_ = printJSON(opts.out, explainErrorView(query, msg, matches))
		} else {
			_, _ = fmt.Fprintln(errWriter(opts), cmd.style.danger("lodo:")+" "+termtext.Line(msg))
		}
		cmd.finish(map[string]any{"matched": false})
		return fail(errors.New(msg))
	}

	decision := findDecision(outcome.Schedule.Decisions, task.ID)
	if decision == nil {
		// Should not happen; synthesize a minimal decision.
		d := planner.TaskDecision{TaskID: task.ID, Text: task.Text, Graph: task.Graph}
		decision = &d
	}

	prov := outcome.Provenance[task.ID]
	report := findShortfall(outcome.Schedule.Report.Tasks, task.ID)
	issues := issuesForTask(outcome.Issues, task.ID)
	loc, _ := cmd.cfg.Scheduling.Location()
	if loc == nil {
		loc = time.UTC
	}
	gran, _ := config.ParseGranularity(cmd.cfg.Scheduling.Granularity)
	if gran == 0 {
		gran = 15 * time.Minute
	}
	predecessors := explainPredecessors(outcome.Schedule.Decisions, decision.Ordering.Position)
	spill := explainSpilloverFor(*decision)

	if opts.json {
		view := explainView(explainViewInput{
			decision:     *decision,
			task:         *task,
			provenance:   prov,
			issues:       issues,
			report:       report,
			tasks:        outcome.Tasks,
			predecessors: predecessors,
			spillover:    spill,
			busy:         busyView(outcome.Busy),
			now:          now,
			timezone:     loc.String(),
			granularity:  gran.String(),
			windowDays:   cmd.cfg.Scheduling.WindowDays,
			calendar:     outcome.Busy.WriteCalendar != "" || len(outcome.Busy.Sources) > 0,
			dispositions: len(outcome.Dispositions),
		})
		if err := printJSON(opts.out, view); err != nil {
			return fail(err)
		}
	} else {
		renderExplainText(opts.out, cmd.cfg, outcome, *task, *decision, prov, report, issues, predecessors, spill, gran, now, opts.verbose, cmd.style)
	}
	logBusyWarnings(opts, cmd.name, outcome.Busy)
	cmd.finish(map[string]any{"task": task.ID, "reason": decision.Outcome.Reason})
	return nil
}

func explainPredecessors(decisions []planner.TaskDecision, pos int) []string {
	if pos <= 1 {
		return nil
	}
	type pair struct {
		pos int
		id  string
	}
	var pairs []pair
	for _, d := range decisions {
		if d.Ordering.Position > 0 && d.Ordering.Position < pos {
			pairs = append(pairs, pair{pos: d.Ordering.Position, id: d.TaskID})
		}
	}
	slices.SortFunc(pairs, func(a, b pair) int { return cmp.Compare(a.pos, b.pos) })
	out := make([]string, 0, len(pairs))
	for _, p := range pairs {
		out = append(out, p.id)
	}
	return out
}

func findTask(tasks []model.Task, query string) (*model.Task, []model.Task, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil, fmt.Errorf("empty query")
	}
	lq := strings.ToLower(q)
	var exact, prefix, text []model.Task
	for i := range tasks {
		t := tasks[i]
		id := strings.ToLower(t.ID)
		if id == lq {
			exact = append(exact, t)
		} else if strings.HasPrefix(id, lq) {
			prefix = append(prefix, t)
		}
		blob := strings.ToLower(t.Text + " " + t.ID)
		if t.Graph != "" {
			blob = strings.ToLower("["+t.Graph+"] "+t.Text) + " " + id
		}
		if strings.Contains(blob, lq) {
			text = append(text, t)
		}
	}
	if len(exact) == 1 {
		return &exact[0], nil, nil
	}
	if len(exact) > 1 {
		return nil, exact, nil
	}
	if len(prefix) == 1 {
		return &prefix[0], nil, nil
	}
	if len(prefix) > 1 {
		return nil, prefix, nil
	}
	if len(text) == 1 {
		return &text[0], nil, nil
	}
	if len(text) > 1 {
		return nil, text, nil
	}
	return nil, nil, nil
}

func formatTaskMatches(tasks []model.Task) string {
	parts := make([]string, 0, len(tasks))
	for _, t := range tasks {
		label := t.ID
		if t.Text != "" {
			label = t.ID + " " + t.Text
		}
		if t.Graph != "" {
			label = "[" + t.Graph + "] " + label
		}
		parts = append(parts, label)
	}
	return termtext.Line(strings.Join(parts, "; "))
}

func findDecision(decisions []planner.TaskDecision, id string) *planner.TaskDecision {
	for i := range decisions {
		if decisions[i].TaskID == id {
			return &decisions[i]
		}
	}
	return nil
}

func findShortfall(reports []planner.TaskReport, id string) *planner.TaskReport {
	for i := range reports {
		if reports[i].TaskID == id {
			return &reports[i]
		}
	}
	return nil
}

func issuesForTask(issues []resolve.Issue, id string) []resolve.Issue {
	var out []resolve.Issue
	lid := strings.ToLower(id)
	for _, is := range issues {
		if strings.Contains(strings.ToLower(is.Context), lid) || strings.Contains(strings.ToLower(is.Detail), lid) {
			out = append(out, is)
		}
	}
	slices.SortFunc(out, func(a, b resolve.Issue) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Context, b.Context))
	})
	return out
}

func renderExplainText(w io.Writer, cfg config.Config, outcome run.CheckOutcome, task model.Task, d planner.TaskDecision, prov resolve.TaskProvenance, report *planner.TaskReport, issues []resolve.Issue, predecessors []string, spill *wire.Spillover, gran time.Duration, now time.Time, verbose bool, st styler) {
	loc := schedulingLocation(cfg)
	printLine := func(line string) {
		_, _ = fmt.Fprintln(w, termtext.Line(line))
	}
	_, _ = fmt.Fprintln(w, st.header(termtext.Line("Explain: "+graphLabel(outcome.Tasks, task.ID))))
	printLine(fmt.Sprintf("  id: %s", task.ID))
	if task.Graph != "" {
		printLine(fmt.Sprintf("  graph: %s", task.Graph))
	}
	printLine(fmt.Sprintf("  marker: %s  duration: %s  container: %v", task.Marker, task.Duration, task.Container))
	required := norm.Units(task.Duration, gran)
	_, _ = fmt.Fprintln(w, st.bold("\nEligibility:"))
	printLine(fmt.Sprintf("  considered: %v  required: %d  stood_down: %d  pinned: %d  flexible: %d",
		d.Eligibility.Considered, d.Eligibility.RequiredSlots, d.Eligibility.StoodDownSlots, d.Eligibility.PinnedSlots, d.Eligibility.FlexibleSlots))
	printLine(fmt.Sprintf("  granularity: %s → %d slots (ceil duration/granularity); floor %d slots per block%s",
		gran, required, placementFloor(d), floorNote(d)))
	if d.Eligibility.SkipReason != "" {
		printLine(fmt.Sprintf("  skip: %s", d.Eligibility.SkipReason))
	}
	if d.Eligibility.BeyondHorizon {
		printLine("  beyond_horizon: true (not due yet)")
	}

	_, _ = fmt.Fprintln(w, st.bold("\nEffective properties (resolved):"))
	if len(prov.Properties) == 0 {
		printLine("  (no provenance recorded)")
	}
	for _, p := range prov.Properties {
		src := p.Source
		if p.SourceID != "" {
			src += " (" + p.SourceID + ")"
		}
		inh := ""
		if p.Inherited {
			inh = ", inherited"
		}
		printLine(fmt.Sprintf("  %s = %q  [%s%s]", p.Property, p.Value, src, inh))
	}

	renderDispositionsText(w, d, loc, st)

	_, _ = fmt.Fprintln(w, st.bold("\nOrdering / tie-breaks (actual task ordering):"))
	printLine(fmt.Sprintf("  kind: %s  priority: %s (rank %d)  outline_order: %d  graph_order: %d  plan_end: %s",
		d.Ordering.Kind, d.Ordering.Priority, d.Ordering.PriorityRank, d.Ordering.OutlineOrder, d.Ordering.GraphOrder, d.Ordering.PlanEnd))
	if d.Ordering.Position > 0 {
		printLine(fmt.Sprintf("  consideration: #%d of %d", d.Ordering.Position, d.Ordering.Total))
	} else {
		printLine(fmt.Sprintf("  consideration: unconsidered (total %d in order)", d.Ordering.Total))
	}
	if d.Ordering.TieBreak != "" {
		printLine(fmt.Sprintf("  tie-break: %s", d.Ordering.TieBreak))
	}
	if d.Ordering.TieBreakDetail != "" {
		printLine(fmt.Sprintf("  tie-break detail: %s", d.Ordering.TieBreakDetail))
	}
	printLine("  order: dependencies first (topological), then time-bound before flexible; time-bound by plan-end, then graph-order, priority, outline-order, graph, id; flexible by graph-order, priority, outline-order, graph, id. Outline-order is the final positional tie-break among equals: moving a block re-prioritises it.")
	if len(predecessors) > 0 {
		printLine(fmt.Sprintf("  earlier in order (%d): %s", len(predecessors), strings.Join(predecessorLabels(outcome, predecessors), ", ")))
		printLine("  (earlier tasks win contested slots; the schedule is computed from scratch, so staying put is emergent, not remembered)")
	}

	_, _ = fmt.Fprintln(w, st.bold("\nDependency gate:"))
	printLine(fmt.Sprintf("  depends: %v", d.Dependency.Depends))
	printLine(fmt.Sprintf("  blocked: %v  reason: %s  blocked_by: %v", d.Dependency.Blocked, d.Dependency.BlockReason, d.Dependency.BlockedBy))
	if !d.Dependency.LowerBound.IsZero() {
		printLine(fmt.Sprintf("  dependency lower bound: %s", d.Dependency.LowerBound.In(loc).Format(time.RFC3339)))
	}
	if d.Dependency.CycleMember {
		_, _ = fmt.Fprintln(w, st.danger("  cycle_member: true"))
	}
	if d.Dependency.PinViolation {
		_, _ = fmt.Fprintln(w, st.danger("  pin_precedes_dependency: true"))
	}

	_, _ = fmt.Fprintln(w, st.bold("\nPlan / window:"))
	printLine(fmt.Sprintf("  overdue: %v  plan_start: %s  plan_end: %s  horizon_end: %s",
		d.Window.Overdue, d.Window.PlanStart, d.Window.PlanEnd, d.Window.HorizonEnd))
	if !d.Window.From.IsZero() {
		printLine(fmt.Sprintf("  effective from: %s", d.Window.From.In(loc).Format(time.RFC3339)))
	}
	if !d.Window.To.IsZero() {
		printLine(fmt.Sprintf("  effective to:   %s", d.Window.To.In(loc).Format(time.RFC3339)))
	}
	if !d.Window.Bound.IsZero() {
		printLine(fmt.Sprintf("  bound (now/deps): %s", d.Window.Bound.In(loc).Format(time.RFC3339)))
	}

	_, _ = fmt.Fprintln(w, st.bold("\nTime Maps / tiers (actual planner passes, ADR 0014):"))
	printLine(fmt.Sprintf("  requested: %v  primary: %v  fallback: %v  best_tier: %s  no_upward_spill: %v",
		d.TimeMaps.Requested, d.TimeMaps.Primary, d.TimeMaps.Fallback, d.TimeMaps.BestTier, d.TimeMaps.NoUpwardSpill))
	for _, p := range d.TimeMaps.Passes {
		role := "primary"
		if !p.Primary {
			role = "fallback"
		}
		printLine(fmt.Sprintf("  pass tier=%s %s: before=%d placed=%d after=%d floor=%d eligible_tier=%d in_window=%d free=%d runs=%d below_floor_runs=%d rejected_busy=%d (external=%d pin=%d pinned=%d placed-earlier=%d) rejected_out_of_window=%d (before-bound=%d outside-plan=%d) rejected_below_floor_slots=%d",
			p.Tier, role, p.SlotsBefore, p.SlotsPlaced, p.SlotsAfter, p.Floor, p.EligibleTierSlots, p.WindowSlots, p.FreeSlots, p.RunsConsidered, p.RunsBelowFloor, p.RejectedBusy, p.RejectedExternal, p.RejectedPin, p.RejectedPinned, p.RejectedPlaced, p.RejectedOutOfWindow, p.RejectedBeforeBound, p.RejectedOutsidePlan, p.RejectedBelowFloor))
		if p.Comparator != nil {
			printLine(fmt.Sprintf("    comparator (ADR 0010): completeness=%d chosen_blocks=%d keys=%v", p.Comparator.Completeness, p.Comparator.ChosenBlocks, p.Comparator.DecisionKeys))
			for _, a := range p.Comparator.Allocations {
				printLine(fmt.Sprintf("      alloc: %s slots=%d run_slots=%d", a.RunStart.In(loc).Format("Mon 15:04"), a.Slots, a.RunSlots))
			}
		}
	}
	if spill != nil {
		printLine(fmt.Sprintf("  spillover: %s", spill.Summary))
	}

	_, _ = fmt.Fprintln(w, st.bold("\nFinal blocks / shortfall:"))
	if len(d.Blocks) == 0 {
		printLine("  (no blocks)")
	}
	for _, b := range d.Blocks {
		line := fmt.Sprintf("  [%d] %s %s-%s (%d slots)", b.Index, b.Kind, b.Start.In(loc).Format("Mon 15:04"), b.End.In(loc).Format("15:04"), b.Slots)
		if !b.RunStart.IsZero() {
			line += fmt.Sprintf(" from run %s (%d slots)", b.RunStart.In(loc).Format("Mon 15:04"), b.RunSlots)
		}
		printLine(line)
	}
	out := d.Outcome
	summary := fmt.Sprintf("  outcome: required=%d placed=%d stood_down=%d shortfall=%d reason=%q", out.Required, out.Placed, out.StoodDown, out.Shortfall, out.Reason)
	if len(out.BlockedBy) > 0 {
		summary += fmt.Sprintf(" blocked_by=%v", out.BlockedBy)
	}
	if out.Reason == "" {
		_, _ = fmt.Fprintln(w, st.success(termtext.Line(summary)))
	} else {
		_, _ = fmt.Fprintln(w, st.warning(termtext.Line(summary)))
	}

	if len(issues) > 0 {
		_, _ = fmt.Fprintln(w, st.warning("\nGraph issues:"))
		for _, is := range issues {
			printLine(fmt.Sprintf("  [%s] %s: %s", is.Kind, is.Context, is.Detail))
		}
	}
	if report != nil && report.Reason == planner.ReasonPinPrecedesDependency {
		_, _ = fmt.Fprintln(w, st.danger("  Note: pin precedes dependency (Pin kept at authored time; order violated)."))
	}
	if outcome.Busy.WriteCalendar == "" && len(outcome.Busy.Sources) == 0 {
		_, _ = fmt.Fprintln(w, st.dim("\nNote: no calendar context (degraded fallback) — busy time/reconcile not applied; placement may differ from `lodo check`/`schedule` with calendar access."))
	}
	if verbose {
		renderConsiderationOrder(w, outcome, d.TaskID, st)
	}
	printBusyText(w, outcome.Busy, st)
}

func placementFloor(d planner.TaskDecision) int {
	if d.Placement != nil {
		return d.Placement.Floor
	}
	if len(d.TimeMaps.Passes) > 0 {
		return d.TimeMaps.Passes[0].Floor
	}
	return 2
}

func floorNote(d planner.TaskDecision) string {
	if d.Placement != nil && d.Placement.RequiredSlots == 1 {
		return " (single-slot task: floor 1)"
	}
	return ""
}

func renderDispositionsText(w io.Writer, d planner.TaskDecision, loc *time.Location, st styler) {
	_, _ = fmt.Fprintln(w, st.bold("\nDispositions (reconciled user moves/deletes):"))
	if len(d.Dispositions) == 0 {
		_, _ = fmt.Fprintln(w, "  (none: no pinned or stood-down blocks; moves would appear here as pinned and deletes as stood-down)")
		return
	}
	for _, disp := range d.Dispositions {
		switch disp.Kind {
		case model.DispositionPinned:
			line := fmt.Sprintf("  pinned block %d: %s-%s (user move honoured exactly, never snapped)",
				disp.BlockIndex, disp.Start.In(loc).Format("Mon 15:04"), disp.End.In(loc).Format("15:04"))
			_, _ = fmt.Fprintln(w, termtext.Line(line))
		case model.DispositionStoodDown:
			line := fmt.Sprintf("  stood-down block %d: %d slots (user delete; not recreated until inputs change)",
				disp.BlockIndex, disp.Slots)
			_, _ = fmt.Fprintln(w, termtext.Line(line))
		default:
			line := fmt.Sprintf("  %s block %d", disp.Kind, disp.BlockIndex)
			_, _ = fmt.Fprintln(w, termtext.Line(line))
		}
	}
}

func predecessorLabels(outcome run.CheckOutcome, ids []string) []string {
	byText := textByTasks(outcome.Tasks)
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		text := byText[id]
		if text == "" {
			text = id
		} else {
			text = id + " " + text
		}
		out = append(out, termtext.Line(text))
	}
	return out
}

func renderConsiderationOrder(w io.Writer, outcome run.CheckOutcome, currentID string, st styler) {
	decisions := append([]planner.TaskDecision(nil), outcome.Schedule.Decisions...)
	slices.SortFunc(decisions, compareConsiderationOrder)
	_, _ = fmt.Fprintln(w, st.bold("\nConsideration order (--verbose):"))
	for _, d := range decisions {
		marker := " "
		if d.TaskID == currentID {
			marker = ">"
		}
		pos := "unconsidered"
		if d.Ordering.Position > 0 {
			pos = fmt.Sprintf("#%d/%d", d.Ordering.Position, d.Ordering.Total)
		}
		line := fmt.Sprintf("  %s %s %s (%s, tie-break %s): placed=%d shortfall=%d reason=%q",
			marker, pos, graphLabel(outcome.Tasks, d.TaskID), d.Ordering.Kind, d.Ordering.TieBreak, d.Outcome.Placed, d.Outcome.Shortfall, d.Outcome.Reason)
		_, _ = fmt.Fprintln(w, termtext.Line(line))
	}
}
