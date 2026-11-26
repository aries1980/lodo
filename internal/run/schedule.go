// Schedule path: reconcile first, then resolve, plan, write the calendar
// before committing the store (ADR 0007). Now is injected, never read.
package run

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/aries1980/lodo/internal/calendar"
	"github.com/aries1980/lodo/internal/config"
	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/keep"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/norm"
	"github.com/aries1980/lodo/internal/planner"
	"github.com/aries1980/lodo/internal/reconcile"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/set"
	"github.com/aries1980/lodo/internal/store"
)

const maxScheduleAttempts = 3

// WriteOp is one calendar mutation schedule performed, for --verbose and
// --json. Struct-only, never map-keyed.
type WriteOp struct {
	Op         string // insert, patch, delete
	EventID    string
	ETag       string `json:"-"` // observed event ETag for If-Match conditional writes
	TaskID     string
	Graph      string // source graph slug; empty in single-graph mode
	BlockIndex int
	Start      time.Time
	End        time.Time
	Summary    string // Task's current text for insert/patch; empty for delete
}

// Orphan is one Managed event with no home in the current plan: its
// task/block does not resolve, or the plan keeps no Block for it. Check
// lists these; schedule deletes them.
type Orphan struct {
	EventID string
	TaskID  string
	Block   int // -1 when the private pointer is unusable
	Summary string
}

// ScheduleOutcome is one schedule run: Scheduled, the effective dispositions
// it planned with, the calendar writes it issued, and the orphaned events it
// removed.
type ScheduleOutcome struct {
	Scheduled
	Dispositions []model.Disposition // effective, what the planner saw
	Reconciled   reconcile.Result    // what this run folded in
	Writes       []WriteOp
	Orphans      []Orphan
}

// resolveAndPlanSources resolves every graph fresh and plans with the
// effective dispositions. Single-graph callers wrap it with one Source.
func resolveAndPlanSources(ctx context.Context, sources []Source, state calendarState, cfg config.Config, now time.Time) (result resolve.Result, combined, effective []model.Disposition, schedule planner.Schedule, err error) {
	result, err = ReadSources(ctx, sources, cfg.Logseq.PrimaryTimeMapsPage(), state.location)
	if err != nil {
		return resolve.Result{}, nil, nil, planner.Schedule{}, err
	}
	combined, effective, schedule, err = planWithSources(result, state, cfg, now)
	if err != nil {
		return resolve.Result{}, nil, nil, planner.Schedule{}, err
	}
	return result, combined, effective, schedule, nil
}

func planWithSources(result resolve.Result, state calendarState, cfg config.Config, now time.Time) (combined, effective []model.Disposition, schedule planner.Schedule, err error) {
	// Active dispositions for this run: stored plus newly reconciled,
	// filtered by the freshly resolved snapshots. Pinned always applies;
	// stood-down applies only while inputs still match. Fresh rows win on
	// the same key (a re-moved pin refreshes its span).
	combined = mergeDispositions(state.storedDisps, timedToDispositions(state.reconciliation.DispositionUpserts))
	effective = reconcile.Effective(result.Tasks, combined)
	activeBlocks := activeManagedBlocks(state.managed, effective, state.granularity, state.location, now)

	schedule, err = planner.Plan(planner.Input{
		Tasks:        result.Tasks,
		TimeMaps:     result.TimeMaps,
		Busy:         state.busyMask,
		Dispositions: effective,
		ActiveBlocks: activeBlocks,
		Now:          now,
		Granularity:  state.granularity,
		WindowDays:   cfg.Scheduling.WindowDays,
		Location:     state.location,
	})
	if err != nil {
		return nil, nil, planner.Schedule{}, err
	}
	return combined, effective, schedule, nil
}

// activeManagedBlocks collects already-started, unended Managed events whose
// block key is not already governed by an effective disposition so routine
// reruns preserve in-progress blocks without pinning them permanently.
func activeManagedBlocks(managed []calendar.Event, effective []model.Disposition, granularity time.Duration, loc *time.Location, now time.Time) []model.Block {
	reserved := make(set.Set[string], len(effective))
	for _, d := range effective {
		reserved.Add(norm.BlockKey(d.TaskID, d.BlockIndex))
	}
	seen := make(set.Set[string], len(managed))
	var active []model.Block
	for _, e := range managed {
		if !e.Managed() || e.Cancelled() {
			continue
		}
		taskID, idx, ok := reconcile.TaskRef(e)
		if !ok {
			continue
		}
		key := norm.BlockKey(taskID, idx)
		if reserved.Has(key) || !seen.Add(key) {
			continue
		}
		start, end, err := e.Span(loc)
		if err != nil {
			continue
		}
		if !start.After(now) && end.After(now) {
			active = append(active, model.Block{
				TaskID: taskID,
				Index:  idx,
				Start:  start,
				End:    end,
				Slots:  norm.Units(end.Sub(start), granularity),
				Kind:   model.BlockFlexible,
			})
		}
	}
	return active
}

// Schedule reconciles first (the anti-clobber rule), resolves, plans with
// active dispositions, diffs the plan against observed Managed events,
// writes the calendar, then commits the store. Calendar writes precede the
// store commit (ADR 0007); a crash between them is adopted on the next run.
func Schedule(ctx context.Context, client graph.Client, cal Calendar, runStore Store, cfg config.Config, now time.Time) (ScheduleOutcome, error) {
	sources := []Source{{Client: client}}
	return ScheduleSources(ctx, sources, cal, runStore, cfg, now)
}

// ScheduleSources reconciles observed Managed events (in memory), resolves the
// graph(s), plans with effective dispositions, diffs/writes the calendar, then
// commits the store and run audit. Calendar writes happen before store commit
// (ADR 0007). The resolved graph is read each run; snapshots are refreshed only
// by schedule commits.
func ScheduleSources(ctx context.Context, sources []Source, cal Calendar, runStore Store, cfg config.Config, now time.Time) (ScheduleOutcome, error) {
	for _, s := range sources {
		if s.Backend == keep.BackendPersonal {
			return ScheduleOutcome{}, fmt.Errorf("keep source %q uses %s, whose sync transport is unverified and blocked from write-enabled `lodo schedule` (use `lodo forecast` or `lodo schedule --dry-run`; see issue #29)", s.Name, s.Backend)
		}
	}

	var result resolve.Result
	var resultReady bool
	var extraIDs []string

	for attempt := 0; attempt < maxScheduleAttempts; attempt++ {
		state, err := loadCalendarStateWithHints(ctx, cal, runStore, cfg, now, extraIDs)
		if err != nil {
			return ScheduleOutcome{}, err
		}
		if !resultReady {
			result, err = ReadSources(ctx, sources, cfg.Logseq.PrimaryTimeMapsPage(), state.location)
			if err != nil {
				return ScheduleOutcome{}, err
			}
			resultReady = true
		}

		_, effective, schedule, err := planWithSources(result, state, cfg, now)
		if err != nil {
			return ScheduleOutcome{}, err
		}

		writes, orphans, planBindings := diffPlan(result.Tasks, schedule, state.managed, state.location)

		// Store commit: reconciled bindings/dispositions plus this plan's
		// bindings, plus refreshed snapshots for every resolved Task. Only
		// schedule writes snapshots.
		snapMap := make(map[string]model.Snapshot, len(result.Tasks))
		for _, task := range result.Tasks {
			snapMap[task.ID] = task.Snapshot()
		}
		allUpserts := append(append([]store.Binding{}, state.reconciliation.BindingUpserts...), planBindings...)
		// Plan bindings win on key collision with reconcile upserts (same span
		// for pinned/adopted when intent is unchanged).
		allUpserts = dedupeBindings(allUpserts)
		bindingDeletes := append(append([]store.BindingKey{}, state.reconciliation.BindingDeletes...), orphansToDeletes(orphans, state.bindings, state.reconciliation)...)
		bindingDeletes = dedupeDeletes(bindingDeletes, planBindings)

		// Record Lodo-initiated deletes before touching the calendar (ADR 0007
		// recovery): a successful delete followed by a failed commit must not
		// read as a user deletion on the next run. User deletions need no
		// pending intent; their events are already gone.
		orphanDeletes := orphansToDeletes(orphans, state.bindings, state.reconciliation)
		orphanDeletes = dedupeDeletes(orphanDeletes, planBindings)
		if err := setPendingDeletes(runStore, orphanDeletes); err != nil {
			return ScheduleOutcome{}, err
		}

		// Calendar first, store second (ADR 0007).
		if err := applyWritesAt(ctx, cal, writes, state.location, now); err != nil {
			var stale *staleWriteError
			if errors.As(err, &stale) {
				if attempt+1 < maxScheduleAttempts {
					if stale.adoptID != "" {
						extraIDs = append(extraIDs, stale.adoptID)
					}
					continue
				}
				return ScheduleOutcome{}, fmt.Errorf("schedule: calendar changed concurrently during write after %d attempts: %w", maxScheduleAttempts, err)
			}
			return ScheduleOutcome{}, err
		}

		if err := runStore.Commit(allUpserts, bindingDeletes, state.reconciliation.DispositionUpserts, snapMap); err != nil {
			return ScheduleOutcome{}, err
		}
		if err := recordRun(runStore, "schedule", state.busyReport, now); err != nil {
			return ScheduleOutcome{}, err
		}

		return ScheduleOutcome{
			Scheduled: Scheduled{
				Tasks: result.Tasks, Issues: result.Issues, Schedule: schedule, Busy: state.busyReport,
			},
			Dispositions: effective, Reconciled: state.reconciliation, Writes: writes, Orphans: orphans,
		}, nil
	}
	return ScheduleOutcome{}, fmt.Errorf("schedule: exhausted %d write attempts", maxScheduleAttempts)
}
