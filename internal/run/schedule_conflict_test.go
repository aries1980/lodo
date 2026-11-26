package run_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aries1980/lodo/internal/calendar"
	"github.com/aries1980/lodo/internal/grid"
	"github.com/aries1980/lodo/internal/keep"
	"github.com/aries1980/lodo/internal/keep/workspace"
	"github.com/aries1980/lodo/internal/logseq"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/reconcile"
	"github.com/aries1980/lodo/internal/run"
	"github.com/aries1980/lodo/internal/store"
)

// conflictCal simulates Google 409/404/412 races: listed events come from
// Busy/List, while allEvents backs Get (including events outside the list
// window).
type conflictCal struct {
	mask      grid.Mask
	managed   []calendar.Event
	allEvents map[string]calendar.Event
	report    calendar.BusyReport
	inserts   []string
	patches   []string
	deletes   []string
	insertFn  func(id string) error
	patchFn   func(id, etag string) error
	deleteFn  func(id, etag string) error
}

func (c *conflictCal) Busy(_ context.Context, _ *grid.Grid, _ time.Time) (grid.Mask, []calendar.Event, calendar.BusyReport, error) {
	return c.mask, c.managed, c.report, nil
}

func (c *conflictCal) List(_ context.Context, _, _ time.Time) ([]calendar.Event, error) {
	return c.managed, nil
}

func (c *conflictCal) Get(_ context.Context, id string) (calendar.Event, error) {
	if c.allEvents != nil {
		if e, ok := c.allEvents[id]; ok {
			return e, nil
		}
	}
	for _, e := range c.managed {
		if e.ID == id {
			return e, nil
		}
	}
	return calendar.Event{}, missingError()
}

func (c *conflictCal) Insert(_ context.Context, e calendar.Event) (calendar.Event, error) {
	c.inserts = append(c.inserts, e.ID)
	if c.insertFn != nil {
		if err := c.insertFn(e.ID); err != nil {
			return calendar.Event{}, err
		}
	}
	return e, nil
}

func (c *conflictCal) Patch(ctx context.Context, id string, e calendar.Event) (calendar.Event, error) {
	return c.PatchIfMatch(ctx, id, "", e)
}

func (c *conflictCal) PatchIfMatch(_ context.Context, id, etag string, _ calendar.Event) (calendar.Event, error) {
	c.patches = append(c.patches, id)
	if c.patchFn != nil {
		if err := c.patchFn(id, etag); err != nil {
			return calendar.Event{}, err
		}
	}
	return calendar.Event{ID: id}, nil
}

func (c *conflictCal) Delete(ctx context.Context, id string) error {
	return c.DeleteIfMatch(ctx, id, "")
}

func (c *conflictCal) DeleteIfMatch(_ context.Context, id, etag string) error {
	c.deletes = append(c.deletes, id)
	if c.deleteFn != nil {
		return c.deleteFn(id, etag)
	}
	return nil
}

func duplicateIDError() error {
	return &calendar.APIError{StatusCode: 409, Message: "The requested identifier already exists.", Path: "calendars/primary/events"}
}

func missingError() error {
	return &calendar.APIError{StatusCode: 404, Message: "Resource has been deleted", Path: "calendars/primary/events/e"}
}

func preconditionFailedError() error {
	return &calendar.APIError{StatusCode: 412, Message: "Precondition Failed", Path: "calendars/primary/events/e"}
}

func TestInsertConflictPatchesExpiredManagedEvent(t *testing.T) {
	cfg := testConfig()
	now := at(9, 8, 0)
	g := grid.Build(now, london, 15*time.Minute, cfg.Scheduling.WindowDays)
	eventID := reconcile.EventID("t-audit", 0)
	pastEvent := calendar.Event{
		ID: eventID, ETag: "\"etag-past\"", Summary: "Audit the ledger",
		Start: calendar.EventTime{DateTime: at(8, 9, 0).Format(time.RFC3339)},
		End:   calendar.EventTime{DateTime: at(8, 9, 30).Format(time.RFC3339)},
		ExtendedProperties: calendar.Extended{Private: map[string]string{
			"lodo": "true", "task": "t-audit", "block": "0",
		}},
	}
	var gotETag string
	cal := &conflictCal{
		mask:      grid.NewMask(g.Len()),
		allEvents: map[string]calendar.Event{eventID: pastEvent},
		report:    calendar.BusyReport{WriteCalendar: "primary", Shared: grid.NewMask(g.Len())},
		insertFn: func(string) error {
			// The expired event lives on the calendar outside the list window.
			return duplicateIDError()
		},
		patchFn: func(_ string, etag string) error {
			gotETag = etag
			return nil
		},
	}
	st := openTestStore(t)

	outcome, err := run.Schedule(t.Context(), newStubClient(busyGraph()), cal, st, cfg, now)
	if err != nil {
		t.Fatalf("Schedule with 409 insert: %v", err)
	}
	if len(outcome.Writes) == 0 {
		t.Fatalf("want the planned insert in Writes, got none")
	}
	if len(cal.patches) != 1 || cal.patches[0] != eventID {
		t.Fatalf("patches = %v, want one patch of %s after the 409", cal.patches, eventID)
	}
	if gotETag != "\"etag-past\"" {
		t.Fatalf("PatchIfMatch etag = %q, want %q", gotETag, "\"etag-past\"")
	}
}

func TestPatchMissingReconcilesAndStandsDown(t *testing.T) {
	cfg := testConfig()
	now := at(9, 8, 0)
	g := grid.Build(now, london, 15*time.Minute, cfg.Scheduling.WindowDays)
	eventID := reconcile.EventID("t-audit", 0)
	// Managed event seen by List at stale times: diffPlan wants a patch, but
	// the user deleted the event before the write. Rather than blindly
	// recreating it, Schedule re-reconciles and stands the deleted block down.
	stale := calendar.Event{
		ID: eventID, ETag: "\"etag-1\"", Summary: "Audit the ledger",
		Start: calendar.EventTime{DateTime: at(9, 10, 0).Format(time.RFC3339)},
		End:   calendar.EventTime{DateTime: at(9, 10, 30).Format(time.RFC3339)},
		ExtendedProperties: calendar.Extended{Private: map[string]string{
			"lodo": "true", "task": "t-audit", "block": "0",
		}},
	}
	var cal *conflictCal
	cal = &conflictCal{
		mask:    grid.NewMask(g.Len()),
		managed: []calendar.Event{stale},
		report:  calendar.BusyReport{WriteCalendar: "primary", Shared: grid.NewMask(g.Len())},
		patchFn: func(string, string) error {
			// Event vanished concurrently on the calendar.
			cal.managed = nil
			return missingError()
		},
	}
	st := openTestStore(t)
	fc, err := run.Forecast(t.Context(), newStubClient(busyGraph()), nil, cfg, now)
	if err != nil {
		t.Fatalf("Forecast: %v", err)
	}
	snap := fc.Tasks[0].Snapshot()
	if err := st.Commit([]store.Binding{{
		TaskID: "t-audit", BlockIndex: 0, EventID: eventID,
		Start: at(9, 10, 0), End: at(9, 10, 30), Slots: 2,
	}}, nil, nil, map[string]model.Snapshot{"t-audit": snap}); err != nil {
		t.Fatalf("seed binding: %v", err)
	}

	outcome, err := run.Schedule(t.Context(), newStubClient(busyGraph()), cal, st, cfg, now)
	if err != nil {
		t.Fatalf("Schedule with 404 patch: %v", err)
	}
	if len(cal.inserts) != 0 {
		t.Fatalf("inserts = %v, want 0 (must not recreate deleted event)", cal.inserts)
	}
	if len(outcome.Schedule.Blocks) != 0 {
		t.Fatalf("blocks = %+v, want stood down on re-reconcile", outcome.Schedule.Blocks)
	}
}

func TestPatch412ReconcilesAndConverges(t *testing.T) {
	cfg := testConfig()
	now := at(9, 8, 0)
	g := grid.Build(now, london, 15*time.Minute, cfg.Scheduling.WindowDays)
	eventID := reconcile.EventID("t-audit", 0)
	// Observed event initially at 10:00..10:30 with etag-1; between List and
	// Patch, user moved it to 11:00..11:30 (etag-2), so PatchIfMatch gets 412.
	// On re-reconcile, Schedule adopts the user's 11:00..11:30 pin with no error.
	stale := calendar.Event{
		ID: eventID, ETag: `"etag-1"`, Summary: "Audit the ledger",
		Start: calendar.EventTime{DateTime: at(9, 10, 0).Format(time.RFC3339)},
		End:   calendar.EventTime{DateTime: at(9, 10, 30).Format(time.RFC3339)},
		ExtendedProperties: calendar.Extended{Private: map[string]string{
			"lodo": "true", "task": "t-audit", "block": "0",
		}},
	}
	userMoved := calendar.Event{
		ID: eventID, ETag: `"etag-2"`, Summary: "Audit the ledger",
		Start: calendar.EventTime{DateTime: at(9, 11, 0).Format(time.RFC3339)},
		End:   calendar.EventTime{DateTime: at(9, 11, 30).Format(time.RFC3339)},
		ExtendedProperties: calendar.Extended{Private: map[string]string{
			"lodo": "true", "task": "t-audit", "block": "0",
		}},
	}
	var cal *conflictCal
	cal = &conflictCal{
		mask:    grid.NewMask(g.Len()),
		managed: []calendar.Event{stale},
		report:  calendar.BusyReport{WriteCalendar: "primary", Shared: grid.NewMask(g.Len())},
		patchFn: func(_ string, etag string) error {
			if etag == `"etag-1"` {
				cal.managed = []calendar.Event{userMoved}
				return preconditionFailedError()
			}
			return nil
		},
	}
	st := openTestStore(t)
	fc, err := run.Forecast(t.Context(), newStubClient(busyGraph()), nil, cfg, now)
	if err != nil {
		t.Fatalf("Forecast: %v", err)
	}
	if err := st.Commit([]store.Binding{{
		TaskID: "t-audit", BlockIndex: 0, EventID: eventID,
		Start: at(9, 10, 0), End: at(9, 10, 30), Slots: 2,
	}}, nil, nil, map[string]model.Snapshot{"t-audit": fc.Tasks[0].Snapshot()}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	outcome, err := run.Schedule(t.Context(), newStubClient(busyGraph()), cal, st, cfg, now)
	if err != nil {
		t.Fatalf("Schedule with 412 patch: %v", err)
	}
	if len(outcome.Schedule.Blocks) != 1 || !outcome.Schedule.Blocks[0].Start.Equal(at(9, 11, 0)) {
		t.Fatalf("blocks = %+v, want user's 11:00..11:30 move adopted after 412", outcome.Schedule.Blocks)
	}
}

func TestDelete412ReconcilesAndConverges(t *testing.T) {
	cfg := testConfig()
	now := at(9, 8, 0)
	g := grid.Build(now, london, 15*time.Minute, cfg.Scheduling.WindowDays)
	orphan := calendar.Event{
		ID: "lodoorphan", ETag: `"etag-o1"`, Summary: "Old task",
		Start: calendar.EventTime{DateTime: at(9, 10, 0).Format(time.RFC3339)},
		End:   calendar.EventTime{DateTime: at(9, 10, 30).Format(time.RFC3339)},
		ExtendedProperties: calendar.Extended{Private: map[string]string{
			"lodo": "true", "task": "t-deleted", "block": "0",
		}},
	}
	var cal *conflictCal
	attempts := 0
	cal = &conflictCal{
		mask:    grid.NewMask(g.Len()),
		managed: []calendar.Event{orphan},
		report:  calendar.BusyReport{WriteCalendar: "primary", Shared: grid.NewMask(g.Len())},
		deleteFn: func(_ string, etag string) error {
			attempts++
			if etag == `"etag-o1"` {
				orphan.ETag = `"etag-o2"`
				cal.managed = []calendar.Event{orphan}
				return preconditionFailedError()
			}
			cal.managed = nil
			return nil
		},
	}
	st := openTestStore(t)
	if _, err := run.Schedule(t.Context(), newStubClient(busyGraph()), cal, st, cfg, now); err != nil {
		t.Fatalf("Schedule with 412 delete: %v", err)
	}
	if attempts != 2 {
		t.Fatalf("delete attempts = %d, want 2 (412 then retry with fresh ETag)", attempts)
	}
}

func TestInsert409RefusesNonManagedEvent(t *testing.T) {
	cfg := testConfig()
	now := at(9, 8, 0)
	g := grid.Build(now, london, 15*time.Minute, cfg.Scheduling.WindowDays)
	eventID := reconcile.EventID("t-audit", 0)
	foreign := calendar.Event{
		ID: eventID, Summary: "User's own event",
		Start: calendar.EventTime{DateTime: at(9, 9, 0).Format(time.RFC3339)},
		End:   calendar.EventTime{DateTime: at(9, 9, 30).Format(time.RFC3339)},
	}
	cal := &conflictCal{
		mask:      grid.NewMask(g.Len()),
		allEvents: map[string]calendar.Event{eventID: foreign},
		report:    calendar.BusyReport{WriteCalendar: "primary", Shared: grid.NewMask(g.Len())},
		insertFn:  func(string) error { return duplicateIDError() },
	}
	st := openTestStore(t)

	_, err := run.Schedule(t.Context(), newStubClient(busyGraph()), cal, st, cfg, now)
	if err == nil || !strings.Contains(err.Error(), "lodo=true") {
		t.Fatalf("Schedule err = %v, want non-managed overwrite refusal", err)
	}
	if len(cal.patches) != 0 {
		t.Fatalf("patches = %v, want 0 (must not overwrite non-managed event)", cal.patches)
	}
	bindings, _, _, err := st.All()
	if err != nil {
		t.Fatal(err)
	}
	if len(bindings) != 0 {
		t.Fatalf("bindings = %+v, want store uncommitted on failure", bindings)
	}
}

func TestInsert409AdoptsFutureManagedEvent(t *testing.T) {
	cfg := testConfig()
	now := at(9, 8, 0)
	g := grid.Build(now, london, 15*time.Minute, cfg.Scheduling.WindowDays)
	eventID := reconcile.EventID("t-audit", 0)
	// Event moved past the 7-day List window (day +10), so List missed it;
	// Insert collides with 409, Get discovers a future Managed event, and
	// re-reconcile adopts/pins it without overwriting its span.
	futureStart := at(19, 10, 0)
	futureEnd := at(19, 10, 30)
	futureEvent := calendar.Event{
		ID: eventID, ETag: `"etag-future"`, Summary: "Audit the ledger",
		Start: calendar.EventTime{DateTime: futureStart.Format(time.RFC3339)},
		End:   calendar.EventTime{DateTime: futureEnd.Format(time.RFC3339)},
		ExtendedProperties: calendar.Extended{Private: map[string]string{
			"lodo": "true", "task": "t-audit", "block": "0",
		}},
	}
	cal := &conflictCal{
		mask:      grid.NewMask(g.Len()),
		allEvents: map[string]calendar.Event{eventID: futureEvent},
		report:    calendar.BusyReport{WriteCalendar: "primary", Shared: grid.NewMask(g.Len())},
		insertFn:  func(string) error { return duplicateIDError() },
	}
	st := openTestStore(t)

	outcome, err := run.Schedule(t.Context(), newStubClient(busyGraph()), cal, st, cfg, now)
	if err != nil {
		t.Fatalf("Schedule with 409 future managed event: %v", err)
	}
	if len(cal.patches) != 0 {
		t.Fatalf("patches = %v, want 0 (must adopt future event without overwriting)", cal.patches)
	}
	if len(outcome.Schedule.Blocks) != 1 || !outcome.Schedule.Blocks[0].Start.Equal(futureStart) {
		t.Fatalf("blocks = %+v, want adopted future span %v", outcome.Schedule.Blocks, futureStart)
	}
}

func TestSchedulePreservesActiveBlockAcrossRerun(t *testing.T) {
	cfg := testConfig()
	fc := newFakeCal()
	base := fc.mount(t)
	cal := calendarClient(t, base)
	st := openTestStore(t)

	// 08:00: schedule 1h task -> placed 09:00..10:00.
	g1 := graphFixture{
		pages: []*logseq.Page{memPage("2026-11-09"), memPage("Time Maps")},
		trees: map[string][]*logseq.Block{
			"Time Maps": {mapDeepWork},
			"2026-11-09": {
				props(marked("TODO", "t-active", "TODO Active work"), map[string]any{"duration": "1h", "priority": "B"}),
			},
		},
	}
	if _, err := run.Schedule(t.Context(), newStubClient(g1), cal, st, cfg, at(9, 8, 0)); err != nil {
		t.Fatalf("initial Schedule: %v", err)
	}
	fc.resetWrites()

	// 09:15 (mid-block): higher-priority task arrives; t-active (09:00..10:00)
	// must stay at 09:00..10:00 with no patch to t-active and no permanent pin.
	g2 := graphFixture{
		pages: []*logseq.Page{memPage("2026-11-09"), memPage("Time Maps")},
		trees: map[string][]*logseq.Block{
			"Time Maps": {mapDeepWork},
			"2026-11-09": {
				props(marked("TODO", "t-urgent", "TODO Urgent work"), map[string]any{"duration": "30m", "priority": "A"}),
				props(marked("TODO", "t-active", "TODO Active work"), map[string]any{"duration": "1h", "priority": "B"}),
			},
		},
	}
	outcome2, err := run.Schedule(t.Context(), newStubClient(g2), cal, st, cfg, at(9, 9, 15))
	if err != nil {
		t.Fatalf("mid-block Schedule: %v", err)
	}
	activeID := reconcile.EventID("t-active", 0)
	for _, wr := range outcome2.Writes {
		if wr.EventID == activeID {
			t.Fatalf("active block received unexpected calendar write: %+v", wr)
		}
	}
	_, _, disps, err := st.All()
	if err != nil {
		t.Fatal(err)
	}
	if len(disps) != 0 {
		t.Fatalf("dispositions = %+v, want none (active preservation must not create permanent pins)", disps)
	}

	// Marking t-active DONE removes the active block cleanly.
	g3 := graphFixture{
		pages: []*logseq.Page{memPage("2026-11-09"), memPage("Time Maps")},
		trees: map[string][]*logseq.Block{
			"Time Maps": {mapDeepWork},
			"2026-11-09": {
				props(marked("TODO", "t-urgent", "TODO Urgent work"), map[string]any{"duration": "30m", "priority": "A"}),
				props(marked("DONE", "t-active", "DONE Active work"), map[string]any{"duration": "1h", "priority": "B"}),
			},
		},
	}
	outcome3, err := run.Schedule(t.Context(), newStubClient(g3), cal, st, cfg, at(9, 9, 30))
	if err != nil {
		t.Fatalf("DONE Schedule: %v", err)
	}
	deleted := false
	for _, wr := range outcome3.Writes {
		if wr.Op == "delete" && wr.EventID == activeID {
			deleted = true
		}
	}
	if !deleted {
		t.Fatalf("writes = %+v, want delete of DONE active event %s", outcome3.Writes, activeID)
	}
}

func TestScheduleSourcesRefusesKeepPersonal(t *testing.T) {
	_, err := run.ScheduleSources(t.Context(), []run.Source{{
		Name:    "my-keep",
		Backend: keep.BackendPersonal,
	}}, &conflictCal{}, openTestStore(t), testConfig(), at(9, 8, 0))
	if err == nil || !strings.Contains(err.Error(), keep.BackendPersonal) {
		t.Fatalf("ScheduleSources err = %v, want keep-personal gate error", err)
	}
}

func TestActiveBlockExpiresAfterEndTime(t *testing.T) {
	cfg := testConfig()
	fc := newFakeCal()
	base := fc.mount(t)
	cal := calendarClient(t, base)
	st := openTestStore(t)

	// 08:00: schedule 30m task -> placed 09:00..09:30.
	g := graphFixture{
		pages: []*logseq.Page{memPage("2026-11-09"), memPage("Time Maps")},
		trees: map[string][]*logseq.Block{
			"Time Maps": {mapDeepWork},
			"2026-11-09": {
				props(marked("TODO", "t-half", "TODO Half-hour task"), map[string]any{"duration": "30m", "priority": "B"}),
			},
		},
	}
	if _, err := run.Schedule(t.Context(), newStubClient(g), cal, st, cfg, at(9, 8, 0)); err != nil {
		t.Fatalf("initial Schedule: %v", err)
	}

	// 09:15: 09:00..09:30 block is active, stays put, and a new 30m task cannot
	// book 09:15..09:30 (placed at 09:30..10:00 instead).
	gMid := graphFixture{
		pages: []*logseq.Page{memPage("2026-11-09"), memPage("Time Maps")},
		trees: map[string][]*logseq.Block{
			"Time Maps": {mapDeepWork},
			"2026-11-09": {
				props(marked("TODO", "t-next", "TODO Next task"), map[string]any{"duration": "30m", "priority": "A"}),
				props(marked("TODO", "t-half", "TODO Half-hour task"), map[string]any{"duration": "30m", "priority": "B"}),
			},
		},
	}
	midOutcome, err := run.Schedule(t.Context(), newStubClient(gMid), cal, st, cfg, at(9, 9, 15))
	if err != nil {
		t.Fatalf("09:15 Schedule: %v", err)
	}
	for _, b := range midOutcome.Schedule.Blocks {
		if b.TaskID == "t-half" && (!b.Start.Equal(at(9, 9, 0)) || !b.End.Equal(at(9, 9, 30))) {
			t.Fatalf("t-half moved at 09:15: %+v", b)
		}
		if b.TaskID == "t-next" && b.Start.Before(at(9, 9, 30)) {
			t.Fatalf("t-next overlapped active t-half remaining time: %+v", b)
		}
	}

	// 09:31 (after 09:30): t-half's 09:00..09:30 event has ended -> follows the
	// existing expiration rule (stands down rather than being recreated).
	afterOutcome, err := run.Schedule(t.Context(), newStubClient(g), cal, st, cfg, at(9, 9, 31))
	if err != nil {
		t.Fatalf("09:31 Schedule: %v", err)
	}
	if len(afterOutcome.Schedule.Blocks) != 0 {
		t.Fatalf("after expiration blocks = %+v, want none (expired block stands down)", afterOutcome.Schedule.Blocks)
	}
	if len(afterOutcome.Dispositions) != 1 || afterOutcome.Dispositions[0].Kind != model.DispositionStoodDown {
		t.Fatalf("after expiration dispositions = %+v, want stood-down disposition", afterOutcome.Dispositions)
	}
}

func TestInterruptedBatchRecoversWithoutFalseStandDown(t *testing.T) {
	cfg := testConfig()
	now := at(9, 8, 0)
	g := grid.Build(now, london, 15*time.Minute, cfg.Scheduling.WindowDays)
	orphanID := reconcile.EventID("t-old", 0)
	auditID := reconcile.EventID("t-audit", 0)

	orphan := calendar.Event{
		ID: orphanID, ETag: `"etag-old"`, Summary: "Old task",
		Start: calendar.EventTime{DateTime: at(9, 9, 0).Format(time.RFC3339)},
		End:   calendar.EventTime{DateTime: at(9, 9, 30).Format(time.RFC3339)},
		ExtendedProperties: calendar.Extended{Private: map[string]string{
			"lodo": "true", "task": "t-old", "block": "0",
		}},
	}
	var cal *conflictCal
	failInsert := true
	cal = &conflictCal{
		mask:    grid.NewMask(g.Len()),
		managed: []calendar.Event{orphan},
		report:  calendar.BusyReport{WriteCalendar: "primary", Shared: grid.NewMask(g.Len())},
		deleteFn: func(id, _ string) error {
			if id == orphanID {
				cal.managed = nil
			}
			return nil
		},
		insertFn: func(string) error {
			if failInsert {
				return &calendar.APIError{StatusCode: 500, Message: "transient server error"}
			}
			return nil
		},
	}
	st := openTestStore(t)
	if err := st.Commit([]store.Binding{{
		TaskID: "t-old", BlockIndex: 0, EventID: orphanID,
		Start: at(9, 9, 0), End: at(9, 9, 30), Slots: 2,
	}}, nil, nil, nil); err != nil {
		t.Fatalf("seed orphan binding: %v", err)
	}

	// Attempt 1 deletes the orphan on the calendar (recording pending_deletes),
	// then fails on Insert before st.Commit runs.
	if _, err := run.Schedule(t.Context(), newStubClient(busyGraph()), cal, st, cfg, now); err == nil {
		t.Fatal("first Schedule succeeded, want 500 insert failure")
	}
	pending, err := st.PendingDeletes()
	if err != nil || len(pending) != 1 || pending[0].TaskID != "t-old" {
		t.Fatalf("pending deletes = %v, %v; want t-old recorded before calendar delete", pending, err)
	}

	// Attempt 2 recovers cleanly: pending delete suppresses false stand-down,
	// t-audit inserts, and Commit clears pending_deletes.
	failInsert = false
	outcome, err := run.Schedule(t.Context(), newStubClient(busyGraph()), cal, st, cfg, now)
	if err != nil {
		t.Fatalf("recovery Schedule: %v", err)
	}
	if len(outcome.Schedule.Blocks) != 1 || outcome.Schedule.Blocks[0].TaskID != "t-audit" {
		t.Fatalf("recovered blocks = %+v, want t-audit placed", outcome.Schedule.Blocks)
	}
	if len(cal.inserts) < 2 || cal.inserts[len(cal.inserts)-1] != auditID {
		t.Fatalf("inserts = %v, want %s", cal.inserts, auditID)
	}
	pending, err = st.PendingDeletes()
	if err != nil || len(pending) != 0 {
		t.Fatalf("pending deletes after recovery = %v, %v; want cleared", pending, err)
	}
	_, _, disps, err := st.All()
	if err != nil {
		t.Fatal(err)
	}
	if len(disps) != 0 {
		t.Fatalf("dispositions = %+v, want no false stood-down disposition for t-old", disps)
	}
}

func TestMixedLogseqKeepFailureLeavesManagedEventsIntact(t *testing.T) {
	failLabels := false
	srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/notes":
			_, _ = w.Write([]byte(`{"notes":[{"name":"notes/k1","title":"Keep","labelIds":["labels/1"],"body":{"list":{"listItems":[{"name":"notes/k1/listItems/1","text":{"text":"TODO Keep task\nduration:: 30m"},"checked":false}]}}}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/notes/k1":
			_, _ = w.Write([]byte(`{"name":"notes/k1","title":"Keep","labelIds":["labels/1"],"body":{"list":{"listItems":[{"name":"notes/k1/listItems/1","text":{"text":"TODO Keep task\nduration:: 30m"},"checked":false}]}}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/labels":
			if failLabels {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error":{"code":404,"message":"labels unavailable"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"labels":[{"name":"labels/1","title":"lodo"}]}`))
		default:
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		}
	}))
	srv.Start()

	keepClient, err := workspace.NewClient(srv.Client(), srv.URL, "lodo")
	if err != nil {
		t.Fatal(err)
	}
	sources := []run.Source{
		{Name: "work", Order: 0, Client: newStubClient(busyGraph()), Backend: "logseq"},
		{Name: "keep", Order: 1, Client: keepClient, Backend: keep.BackendWorkspace},
	}

	cfg := testConfig()
	now := at(9, 8, 0)
	fc := newFakeCal()
	cal := calendarClient(t, fc.mount(t))
	st := openTestStore(t)

	if _, err := run.ScheduleSources(t.Context(), sources, cal, st, cfg, now); err != nil {
		t.Fatalf("initial mixed ScheduleSources: %v", err)
	}
	fc.resetWrites()

	// Next run fails Keep label lookup; Logseq's existing managed event stays
	// intact on the calendar with zero calendar writes.
	failLabels = true
	if _, err := run.ScheduleSources(t.Context(), sources, cal, st, cfg, now); err == nil || !strings.Contains(err.Error(), "resolve label") {
		t.Fatalf("mixed ScheduleSources err = %v, want label error", err)
	}
	if fc.writeCount() != 0 {
		t.Fatalf("failed mixed run issued %d calendar writes, want 0", fc.writeCount())
	}
	auditID := reconcile.EventID("t-audit", 0)
	if _, err := cal.Get(t.Context(), auditID); err != nil {
		t.Fatalf("existing managed event %s missing after failed keep read: %v", auditID, err)
	}
}
