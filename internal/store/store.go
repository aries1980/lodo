// Package store is the system of record (ADR 0001): Task→Block→event-id
// bindings plus input snapshots; the calendar is a projection.
//
// SQLite at ${XDG_STATE_HOME:-~/.local/state}/lodo/lodo.db, opened per run;
// there is no daemon (ADR 0009/CLI). Tables are created if not exists with
// no migration framework in v0.1: if the schema must change later,
// drop-and-adopt is acceptable because the calendar carries the identities.
package store

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/aries1980/lodo/internal/jsonx"
	"github.com/aries1980/lodo/internal/model"
)

// Binding is one projected Block: the Task→Block→event-id row.
type Binding struct {
	BindingKey
	EventID string
	Start   time.Time
	End     time.Time
	Slots   int
}

// BindingKey identifies a binding row for deletion.
type BindingKey struct {
	TaskID     string
	BlockIndex int
}

// Compare orders binding keys by Task ID, then Block index.
func (k BindingKey) Compare(other BindingKey) int {
	return cmp.Or(cmp.Compare(k.TaskID, other.TaskID), cmp.Compare(k.BlockIndex, other.BlockIndex))
}

// TimedDisposition is a disposition row plus its recording time.
// RecordedAt is injected (no wall clock in the store); the caller passes
// the run's Now.
type TimedDisposition struct {
	Disposition model.Disposition
	RecordedAt  time.Time
}

// Store wraps one SQLite file.
type Store struct {
	db   *sql.DB
	path string
}

// Open creates the parent directory if needed and opens the SQLite file at
// path, creating the tables when they do not exist.
func Open(path string) (*Store, error) {
	if path == "" {
		return nil, fmt.Errorf("store: no path")
	}
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("store directory %s: %w", dir, err)
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("store %s: %w", path, err)
	}
	s := &Store{db: db, path: path}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close releases the file.
func (s *Store) Close() error { return s.db.Close() }

// Path returns the SQLite file path this store was opened at.
func (s *Store) Path() string { return s.path }

const metaWriteCalendarID = "write_calendar_id"

// StateSummary describes the local SQLite database for inspection and
// verification.
type StateSummary struct {
	Path            string
	WriteCalendarID string
	Bindings        int
	Snapshots       int
	Dispositions    int
	PendingDeletes  int
	Runs            int
	LastRun         *RunRecord
}

// CalendarMismatchError reports that the store is bound to a different resolved
// write calendar than the active run targets.
type CalendarMismatchError struct {
	Path     string
	Bound    string
	Resolved string
}

func (e *CalendarMismatchError) Error() string {
	return fmt.Sprintf(
		"state %s is bound to calendar %q, not %q; stopped before reconciliation or calendar writes — pass --state <path> for a separate calendar or inspect with `lodo state show`",
		e.Path, e.Bound, e.Resolved,
	)
}

// UnboundStateError reports a non-empty legacy store that lacks a bound write
// calendar identity.
type UnboundStateError struct {
	Summary  StateSummary
	Resolved string
}

func (e *UnboundStateError) Error() string {
	return fmt.Sprintf(
		"state %s has existing scheduling data (%d binding(s), %d disposition(s), %d snapshot(s), %d run(s)) with no bound calendar identity for %q; stopped before reconciliation or calendar writes — run `lodo state verify` or `lodo state bind` to verify and bind it, or pass --state <path>",
		e.Summary.Path, e.Summary.Bindings, e.Summary.Dispositions, e.Summary.Snapshots, e.Summary.Runs, e.Resolved,
	)
}

// migrate creates the v0.1 tables when they do not exist. There is no
// migration framework: schema changes mean drop-and-adopt, acceptable
// because the calendar carries the identities.
func (s *Store) migrate() error {
	const schema = `
CREATE TABLE IF NOT EXISTS store_meta (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS bindings (
  task_id TEXT NOT NULL,
  block_index INTEGER NOT NULL,
  event_id TEXT NOT NULL UNIQUE,
  start TEXT NOT NULL,
  end TEXT NOT NULL,
  slots INTEGER NOT NULL,
  PRIMARY KEY (task_id, block_index)
);
CREATE TABLE IF NOT EXISTS tasks_snapshot (
  task_id TEXT PRIMARY KEY,
  snapshot_json TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS dispositions (
  task_id TEXT NOT NULL,
  block_index INTEGER NOT NULL,
  kind TEXT NOT NULL,
  start TEXT NOT NULL DEFAULT '',
  end TEXT NOT NULL DEFAULT '',
  slots INTEGER NOT NULL DEFAULT 0,
  snapshot_json TEXT NOT NULL DEFAULT '',
  recorded_at TEXT NOT NULL,
  PRIMARY KEY (task_id, block_index)
);
CREATE TABLE IF NOT EXISTS runs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  recorded_at TEXT NOT NULL,
  command TEXT NOT NULL,
  write_calendar TEXT NOT NULL,
  write_events INTEGER NOT NULL DEFAULT 0,
  sources_json TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS pending_deletes (
  task_id TEXT NOT NULL,
  block_index INTEGER NOT NULL,
  PRIMARY KEY (task_id, block_index)
);`
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("store %s: migrate: %w", s.path, err)
	}
	return nil
}

// WriteCalendarID returns the resolved write-calendar identity bound to this
// store, or "" when unbound.
func (s *Store) WriteCalendarID() (string, error) {
	var val string
	err := s.db.QueryRow(`SELECT value FROM store_meta WHERE key=?`, metaWriteCalendarID).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: read write_calendar_id: %w", err)
	}
	return strings.TrimSpace(val), nil
}

// Summary returns row counts, bound calendar identity, and last run info.
func (s *Store) Summary() (StateSummary, error) {
	sum := StateSummary{Path: s.path}
	id, err := s.WriteCalendarID()
	if err != nil {
		return StateSummary{}, err
	}
	sum.WriteCalendarID = id
	counts := []struct {
		table string
		dst   *int
	}{
		{"bindings", &sum.Bindings},
		{"tasks_snapshot", &sum.Snapshots},
		{"dispositions", &sum.Dispositions},
		{"pending_deletes", &sum.PendingDeletes},
		{"runs", &sum.Runs},
	}
	for _, c := range counts {
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM ` + c.table).Scan(c.dst); err != nil {
			return StateSummary{}, fmt.Errorf("store: count %s: %w", c.table, err)
		}
	}
	if sum.Runs > 0 {
		rec, err := s.LastRun()
		if err != nil {
			return StateSummary{}, err
		}
		sum.LastRun = &rec
	}
	return sum, nil
}

// EnsureWriteCalendar verifies that this store matches resolvedID. An empty
// store automatically binds to resolvedID; a mismatched store or non-empty
// unbound store returns an actionable error before reconciliation runs.
func (s *Store) EnsureWriteCalendar(resolvedID string) error {
	resolvedID = strings.TrimSpace(resolvedID)
	if resolvedID == "" {
		return fmt.Errorf("store: missing write calendar identity")
	}
	var mismatch *CalendarMismatchError
	var unbound *UnboundStateError
	err := s.execTx("ensure write calendar", func(tx *sql.Tx) error {
		bound, err := readWriteCalendarTx(tx)
		if err != nil {
			return err
		}
		if bound != "" {
			if bound != resolvedID {
				mismatch = &CalendarMismatchError{Path: s.path, Bound: bound, Resolved: resolvedID}
				return mismatch
			}
			return nil
		}
		sum, err := summaryTx(tx, s.path)
		if err != nil {
			return err
		}
		if sum.Bindings > 0 || sum.Snapshots > 0 || sum.Dispositions > 0 || sum.PendingDeletes > 0 || sum.Runs > 0 {
			unbound = &UnboundStateError{Summary: sum, Resolved: resolvedID}
			return unbound
		}
		return writeCalendarTx(tx, resolvedID)
	})
	if mismatch != nil {
		return mismatch
	}
	if unbound != nil {
		return unbound
	}
	return err
}

// BindWriteCalendar binds an unbound store to resolvedID. It refuses to
// overwrite an existing binding to a different calendar.
func (s *Store) BindWriteCalendar(resolvedID string) error {
	resolvedID = strings.TrimSpace(resolvedID)
	if resolvedID == "" {
		return fmt.Errorf("store: missing write calendar identity")
	}
	var mismatch *CalendarMismatchError
	err := s.execTx("bind write calendar", func(tx *sql.Tx) error {
		bound, err := readWriteCalendarTx(tx)
		if err != nil {
			return err
		}
		if bound != "" {
			if bound != resolvedID {
				mismatch = &CalendarMismatchError{Path: s.path, Bound: bound, Resolved: resolvedID}
				return mismatch
			}
			return nil
		}
		return writeCalendarTx(tx, resolvedID)
	})
	if mismatch != nil {
		return mismatch
	}
	return err
}

func readWriteCalendarTx(tx *sql.Tx) (string, error) {
	var val string
	err := tx.QueryRow(`SELECT value FROM store_meta WHERE key=?`, metaWriteCalendarID).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: read write_calendar_id: %w", err)
	}
	return strings.TrimSpace(val), nil
}

func writeCalendarTx(tx *sql.Tx, resolvedID string) error {
	if _, err := tx.Exec(
		`INSERT INTO store_meta(key, value) VALUES(?,?)
     ON CONFLICT(key) DO UPDATE SET value=excluded.value`,
		metaWriteCalendarID, resolvedID,
	); err != nil {
		return fmt.Errorf("store: bind write_calendar_id: %w", err)
	}
	return nil
}

func summaryTx(tx *sql.Tx, path string) (StateSummary, error) {
	sum := StateSummary{Path: path}
	counts := []struct {
		table string
		dst   *int
	}{
		{"bindings", &sum.Bindings},
		{"tasks_snapshot", &sum.Snapshots},
		{"dispositions", &sum.Dispositions},
		{"pending_deletes", &sum.PendingDeletes},
		{"runs", &sum.Runs},
	}
	for _, c := range counts {
		if err := tx.QueryRow(`SELECT COUNT(*) FROM ` + c.table).Scan(c.dst); err != nil {
			return StateSummary{}, fmt.Errorf("store: count %s: %w", c.table, err)
		}
	}
	return sum, nil
}

// RunSource is one read calendar's audit row for the run record.
type RunSource struct {
	CalendarID string `json:"calendar_id"`
	Status     string `json:"status"`
	Events     int    `json:"events"`
}

// RunRecord is one schedule/refresh run's calendar audit: the write calendar
// plus per-read-calendar status and counts. Forecast stays store-free by
// design and never records.
type RunRecord struct {
	ID            int64
	RecordedAt    time.Time
	Command       string // schedule or refresh
	WriteCalendar string
	WriteEvents   int
	Sources       []RunSource
}

// RecordRun appends one run's calendar audit. Sources stay in config order.
func (s *Store) RecordRun(command, writeCalendar string, writeEvents int, sources []RunSource, recordedAt time.Time) error {
	raw, err := jsonx.Marshal(sources)
	if err != nil {
		return fmt.Errorf("store: run sources: %w", err)
	}
	if sources == nil {
		raw = []byte("[]")
	}
	if _, err := s.db.Exec(
		`INSERT INTO runs(recorded_at, command, write_calendar, write_events, sources_json) VALUES(?,?,?,?,?)`,
		formatTime(recordedAt), command, writeCalendar, writeEvents, string(raw),
	); err != nil {
		return fmt.Errorf("store: record run: %w", err)
	}
	return nil
}

// LastRun returns the most recent run record, or an error when none exists.
func (s *Store) LastRun() (RunRecord, error) {
	row := s.db.QueryRow(`SELECT id, recorded_at, command, write_calendar, write_events, sources_json FROM runs ORDER BY id DESC LIMIT 1`)
	var rec RunRecord
	var recordedS, sourcesRaw string
	if err := row.Scan(&rec.ID, &recordedS, &rec.Command, &rec.WriteCalendar, &rec.WriteEvents, &sourcesRaw); err != nil {
		return RunRecord{}, fmt.Errorf("store: last run: %w", err)
	}
	recordedAt, err := parseTime(recordedS)
	if err != nil {
		return RunRecord{}, fmt.Errorf("store: run recorded_at: %w", err)
	}
	rec.RecordedAt = recordedAt
	if err := jsonx.Unmarshal([]byte(sourcesRaw), &rec.Sources); err != nil {
		return RunRecord{}, fmt.Errorf("store: run sources: %w", err)
	}
	return rec, nil
}

// All loads every row: bindings, task snapshots and dispositions.
func (s *Store) All() (bindings []Binding, snapshots map[string]model.Snapshot, dispositions []model.Disposition, err error) {
	bindings, err = s.ListBindings()
	if err != nil {
		return nil, nil, nil, err
	}
	snapshots, err = s.Snapshots()
	if err != nil {
		return nil, nil, nil, err
	}
	dispositions, err = s.ListDispositions()
	if err != nil {
		return nil, nil, nil, err
	}
	return bindings, snapshots, dispositions, nil
}

// ListBindings returns every binding row ordered for determinism.
func (s *Store) ListBindings() ([]Binding, error) {
	rows, err := s.db.Query(`SELECT task_id, block_index, event_id, start, end, slots FROM bindings ORDER BY task_id, block_index`)
	if err != nil {
		return nil, fmt.Errorf("store: list bindings: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Binding
	for rows.Next() {
		var b Binding
		var startS, endS string
		if err := rows.Scan(&b.TaskID, &b.BlockIndex, &b.EventID, &startS, &endS, &b.Slots); err != nil {
			return nil, fmt.Errorf("store: scan binding: %w", err)
		}
		start, err := parseTime(startS)
		if err != nil {
			return nil, fmt.Errorf("store: binding %s/%d start: %w", b.TaskID, b.BlockIndex, err)
		}
		end, err := parseTime(endS)
		if err != nil {
			return nil, fmt.Errorf("store: binding %s/%d end: %w", b.TaskID, b.BlockIndex, err)
		}
		b.Start, b.End = start, end
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list bindings: %w", err)
	}
	return out, nil
}

// Snapshots returns the last fully-resolved inputs by task id. Only a
// schedule run's store commit writes these; forecast stays read-only and
// refresh cannot resolve the graph.
func (s *Store) Snapshots() (map[string]model.Snapshot, error) {
	rows, err := s.db.Query(`SELECT task_id, snapshot_json FROM tasks_snapshot ORDER BY task_id`)
	if err != nil {
		return nil, fmt.Errorf("store: list snapshots: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]model.Snapshot{}
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, fmt.Errorf("store: scan snapshot: %w", err)
		}
		snap, err := SnapshotFromJSON(raw)
		if err != nil {
			return nil, fmt.Errorf("store: snapshot %s: %w", id, err)
		}
		out[id] = snap
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list snapshots: %w", err)
	}
	return out, nil
}

// ListDispositions returns every disposition ordered for determinism.
func (s *Store) ListDispositions() ([]model.Disposition, error) {
	rows, err := s.db.Query(`SELECT task_id, block_index, kind, start, end, slots, snapshot_json, recorded_at FROM dispositions ORDER BY task_id, block_index`)
	if err != nil {
		return nil, fmt.Errorf("store: list dispositions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []model.Disposition
	for rows.Next() {
		var taskID, kind, startS, endS, snapRaw, recordedS string
		var blockIndex, slots int
		if err := rows.Scan(&taskID, &blockIndex, &kind, &startS, &endS, &slots, &snapRaw, &recordedS); err != nil {
			return nil, fmt.Errorf("store: scan disposition: %w", err)
		}
		d := model.Disposition{TaskID: taskID, BlockIndex: blockIndex, Kind: model.DispositionKind(kind), Slots: slots}
		if startS != "" {
			start, err := parseTime(startS)
			if err != nil {
				return nil, fmt.Errorf("store: disposition %s/%d start: %w", taskID, blockIndex, err)
			}
			d.Start = start
		}
		if endS != "" {
			end, err := parseTime(endS)
			if err != nil {
				return nil, fmt.Errorf("store: disposition %s/%d end: %w", taskID, blockIndex, err)
			}
			d.End = end
		}
		if snapRaw != "" {
			snap, err := SnapshotFromJSON(snapRaw)
			if err != nil {
				return nil, fmt.Errorf("store: disposition %s/%d snapshot: %w", taskID, blockIndex, err)
			}
			d.Snapshot = snap
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list dispositions: %w", err)
	}
	return out, nil
}

// Commit applies one run's store writes atomically: binding upserts and
// deletes, disposition upserts, and refreshed task snapshots. It also clears
// pending deletes for keys this commit resolves (upserted or deleted), so a
// crash-recovered Lodo-initiated delete does not linger after the plan
// recreates the block.
//
// Contract (ADR 0007): callers perform calendar writes before Commit. A crash
// between calendar writes and Commit may leave managed/lodo events without a
// local row; reconciliation on the next run adopts/reconciles them. Deletes
// Lodo itself issued are recorded via SetPendingDeletes before the calendar
// writes, so recovery can tell them apart from user deletions. All writes
// run in a single SQLite transaction; times are stored as UTC RFC3339Nano.
func (s *Store) Commit(bindingUpserts []Binding, bindingDeletes []BindingKey, dispositions []TimedDisposition, snapshots map[string]model.Snapshot) error {
	return s.execTx("commit", func(tx *sql.Tx) error {
		for _, b := range bindingUpserts {
			if b.TaskID == "" || b.EventID == "" {
				return fmt.Errorf("store: upsert binding %s/%d: missing identity", b.TaskID, b.BlockIndex)
			}
			if _, err := tx.Exec(
				`INSERT INTO bindings(task_id, block_index, event_id, start, end, slots) VALUES(?,?,?,?,?,?)
			 ON CONFLICT(task_id, block_index) DO UPDATE SET event_id=excluded.event_id, start=excluded.start, end=excluded.end, slots=excluded.slots`,
				b.TaskID, b.BlockIndex, b.EventID, formatTime(b.Start), formatTime(b.End), b.Slots,
			); err != nil {
				return fmt.Errorf("store: upsert binding %s/%d: %w", b.TaskID, b.BlockIndex, err)
			}
		}
		for _, k := range bindingDeletes {
			if _, err := tx.Exec(`DELETE FROM bindings WHERE task_id=? AND block_index=?`, k.TaskID, k.BlockIndex); err != nil {
				return fmt.Errorf("store: delete binding %s/%d: %w", k.TaskID, k.BlockIndex, err)
			}
		}
		for _, td := range dispositions {
			d := td.Disposition
			snapRaw, err := SnapshotToJSON(d.Snapshot)
			if err != nil {
				return fmt.Errorf("store: disposition %s/%d snapshot: %w", d.TaskID, d.BlockIndex, err)
			}
			if _, err := tx.Exec(
				`INSERT INTO dispositions(task_id, block_index, kind, start, end, slots, snapshot_json, recorded_at) VALUES(?,?,?,?,?,?,?,?)
			 ON CONFLICT(task_id, block_index) DO UPDATE SET kind=excluded.kind, start=excluded.start, end=excluded.end, slots=excluded.slots, snapshot_json=excluded.snapshot_json, recorded_at=excluded.recorded_at`,
				d.TaskID, d.BlockIndex, string(d.Kind), formatOptionalTime(d.Start), formatOptionalTime(d.End), d.Slots, snapRaw, formatTime(td.RecordedAt),
			); err != nil {
				return fmt.Errorf("store: upsert disposition %s/%d: %w", d.TaskID, d.BlockIndex, err)
			}
		}
		for id, snap := range snapshots {
			raw, err := SnapshotToJSON(snap)
			if err != nil {
				return fmt.Errorf("store: snapshot %s: %w", id, err)
			}
			if _, err := tx.Exec(
				`INSERT INTO tasks_snapshot(task_id, snapshot_json) VALUES(?,?)
			 ON CONFLICT(task_id) DO UPDATE SET snapshot_json=excluded.snapshot_json`,
				id, raw,
			); err != nil {
				return fmt.Errorf("store: upsert snapshot %s: %w", id, err)
			}
		}
		for _, k := range bindingDeletes {
			if err := clearPendingDelete(tx, k); err != nil {
				return err
			}
		}
		for _, b := range bindingUpserts {
			if err := clearPendingDelete(tx, b.BindingKey); err != nil {
				return err
			}
		}
		return nil
	})
}

// PendingDeletes returns Lodo-initiated deletes recorded before calendar
// writes but not yet committed. Recovery uses them to tell Lodo's own
// cleanup apart from user deletions.
func (s *Store) PendingDeletes() ([]BindingKey, error) {
	rows, err := s.db.Query(`SELECT task_id, block_index FROM pending_deletes ORDER BY task_id, block_index`)
	if err != nil {
		return nil, fmt.Errorf("store: list pending deletes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []BindingKey
	for rows.Next() {
		var k BindingKey
		if err := rows.Scan(&k.TaskID, &k.BlockIndex); err != nil {
			return nil, fmt.Errorf("store: scan pending delete: %w", err)
		}
		out = append(out, k)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list pending deletes: %w", err)
	}
	return out, nil
}

// SetPendingDeletes records Lodo-initiated deletes before calendar writes.
// It runs in its own transaction so a later commit failure still leaves the
// intent for recovery.
func (s *Store) SetPendingDeletes(keys []BindingKey) error {
	if len(keys) == 0 {
		return nil
	}
	return s.execTx("pending deletes", func(tx *sql.Tx) error {
		for _, k := range keys {
			if k.TaskID == "" {
				return fmt.Errorf("store: pending delete %s/%d: missing task", k.TaskID, k.BlockIndex)
			}
			if _, err := tx.Exec(
				`INSERT INTO pending_deletes(task_id, block_index) VALUES(?,?)
			 ON CONFLICT(task_id, block_index) DO NOTHING`,
				k.TaskID, k.BlockIndex,
			); err != nil {
				return fmt.Errorf("store: pending delete %s/%d: %w", k.TaskID, k.BlockIndex, err)
			}
		}
		return nil
	})
}

// snapshotJSON is M2's model.Snapshot marshalled from a struct for
// deterministic field order. No omitempty: nil pointers and null slices
// round-trip as null so empty-vs-missing stays faithful.
type snapshotJSON struct {
	Graph     string          `json:"graph"`
	Text      string          `json:"text"`
	Marker    model.Marker    `json:"marker"`
	Duration  int64           `json:"duration_ns"`
	TimeMaps  []string        `json:"time_maps"`
	Priority  model.Priority  `json:"priority"`
	Deadline  *civilDateJSON  `json:"deadline"`
	PlanStart *civilDateJSON  `json:"plan_start"`
	PlanEnd   *civilDateJSON  `json:"plan_end"`
	Pin       *time.Time      `json:"pin"`
	Depends   []string        `json:"depends"`
	Order     model.OrderMode `json:"order"`
}

type civilDateJSON struct {
	Year  int        `json:"year"`
	Month time.Month `json:"month"`
	Day   int        `json:"day"`
}

// SnapshotToJSON marshals one snapshot with deterministic field order.
func SnapshotToJSON(s model.Snapshot) (string, error) {
	dto := snapshotJSON{
		Graph:    s.Graph,
		Text:     s.Text,
		Marker:   s.Marker,
		Duration: int64(s.Duration),
		TimeMaps: s.TimeMaps,
		Priority: s.Priority,
		Pin:      s.Pin,
		Depends:  s.Depends,
		Order:    s.Order,
	}
	dto.Deadline = civilToJSON(s.Deadline)
	dto.PlanStart = civilToJSON(s.PlanStart)
	dto.PlanEnd = civilToJSON(s.PlanEnd)
	raw, err := jsonx.Marshal(dto)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// SnapshotFromJSON parses one snapshot.
func SnapshotFromJSON(raw string) (model.Snapshot, error) {
	var dto snapshotJSON
	if err := jsonx.Unmarshal([]byte(raw), &dto); err != nil {
		return model.Snapshot{}, err
	}
	out := model.Snapshot{
		Graph:    dto.Graph,
		Text:     dto.Text,
		Marker:   dto.Marker,
		Duration: time.Duration(dto.Duration),
		TimeMaps: dto.TimeMaps,
		Priority: dto.Priority,
		Pin:      dto.Pin,
		Depends:  dto.Depends,
		Order:    dto.Order,
	}
	out.Deadline = civilFromJSON(dto.Deadline)
	out.PlanStart = civilFromJSON(dto.PlanStart)
	out.PlanEnd = civilFromJSON(dto.PlanEnd)
	return out, nil
}

func civilToJSON(d *model.CivilDate) *civilDateJSON {
	if d == nil {
		return nil
	}
	return &civilDateJSON{Year: d.Year, Month: d.Month, Day: d.Day}
}

func civilFromJSON(d *civilDateJSON) *model.CivilDate {
	if d == nil {
		return nil
	}
	return &model.CivilDate{Year: d.Year, Month: d.Month, Day: d.Day}
}

// SnapshotEqual reports whether two snapshots carry the same inputs.
// Times compare by instant (time.Equal), so a JSON round-trip that loses
// the location name still matches; nil pointers must match nil.
func SnapshotEqual(a, b model.Snapshot) bool {
	if a.Graph != b.Graph || a.Text != b.Text || a.Marker != b.Marker || a.Duration != b.Duration || a.Priority != b.Priority || a.Order != b.Order {
		return false
	}
	// Nil and empty slices both mean "none" (len 0); element order matters
	// otherwise.
	if !slices.Equal(a.TimeMaps, b.TimeMaps) {
		return false
	}
	if !civilEqual(a.Deadline, b.Deadline) || !civilEqual(a.PlanStart, b.PlanStart) || !civilEqual(a.PlanEnd, b.PlanEnd) {
		return false
	}
	if !slices.Equal(a.Depends, b.Depends) {
		return false
	}
	if a.Pin == nil || b.Pin == nil {
		return a.Pin == nil && b.Pin == nil
	}
	return a.Pin.Equal(*b.Pin)
}

func civilEqual(a, b *model.CivilDate) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
