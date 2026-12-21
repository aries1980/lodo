package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/aries1980/lodo/internal/calendar"
	"github.com/aries1980/lodo/internal/config"
	"github.com/aries1980/lodo/internal/jsonx"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/planner"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
	"github.com/aries1980/lodo/internal/store"
	"github.com/aries1980/lodo/internal/wire"
)

func assertCLINoRawControlExceptNewline(t *testing.T, out string) {
	t.Helper()
	for _, r := range out {
		if r != '\n' && unicode.IsControl(r) {
			t.Fatalf("human output contains raw control %U: %q", r, out)
		}
	}
}

func controlCharsFixture() (run.CheckOutcome, config.Config, time.Time) {
	now := time.Date(2026, time.November, 11, 10, 0, 0, 0, time.UTC)
	cfg := config.Config{
		Calendar: config.Calendar{ID: "cal\x1b[2J\nInjectedCalendar"},
		Scheduling: config.Scheduling{
			Granularity: "15m",
			WindowDays:  14,
			Timezone:    "UTC",
		},
	}
	task := model.Task{
		ID:       "task\x1b[2J\nInjectedID",
		Text:     "**Task** \x1b[2J\nInjected — café 🚀",
		Graph:    "work\nInjectedGraph",
		Duration: 30 * time.Minute,
		TimeMaps: []string{"deep\x1b[31m\nInjectedMap"},
		Priority: model.PriorityA,
		Depends:  []string{"dep\x1b[2J\nInjectedDep"},
	}
	dep := model.Task{
		ID:       task.Depends[0],
		Text:     "Dependency\r\nInjectedDepText",
		Graph:    task.Graph,
		Duration: 15 * time.Minute,
	}
	tasks := []model.Task{task, dep}
	issues := []resolve.Issue{{
		Kind:    resolve.IssueBadProperty,
		Context: "context\x1b[2J\nInjectedContext",
		Detail:  "detail\r\nInjectedDetail\t\u009b",
	}}
	blocks := []model.Block{{
		TaskID: task.ID,
		Index:  0,
		Start:  now,
		End:    now.Add(30 * time.Minute),
		Slots:  2,
		Kind:   model.BlockFlexible,
	}}
	report := []planner.TaskReport{{
		TaskID:    task.ID,
		Required:  2,
		Placed:    0,
		Shortfall: 2,
		Reason:    planner.Reason("reason\x1b[2J\nInjectedReason"),
		BlockedBy: []string{dep.ID},
	}}
	suggestions := []planner.Suggestion{{
		TaskID: task.ID,
		Reason: "suggest\x1b[2J",
		Change: "change\nInjectedChange",
		Impact: "impact\rInjectedImpact",
		Tier:   "tier\tInjectedTier",
	}}
	explanations := []planner.Explanation{{
		TaskID: task.ID, BlockIndex: 0, Kind: model.BlockFlexible,
		Start: now, Slots: 2,
	}}
	decisions := []planner.TaskDecision{{
		TaskID: task.ID,
		Text:   task.Text,
		Graph:  task.Graph,
		Eligibility: planner.Eligibility{
			RequiredSlots: 2,
			SkipReason:    "skip\x1b[2J\nInjectedSkip",
		},
		Ordering: planner.Ordering{
			Kind:           "blocked\x1b[2J",
			Priority:       "A\nInjectedPriority",
			PlanEnd:        "plan-end\rInjectedEnd",
			TieBreak:       "tie\x1b[2J",
			TieBreakDetail: "detail\nInjectedTie",
		},
		Dependency: planner.Dependency{
			Depends:     task.Depends,
			Blocked:     true,
			BlockReason: "blocked\x1b[2J\nInjectedBlock",
			BlockedBy:   task.Depends,
		},
		Window: planner.Window{
			PlanStart:  "plan-start\x1b[2J",
			PlanEnd:    "plan-end\nInjectedWindow",
			HorizonEnd: "horizon\rInjectedHorizon",
		},
		TimeMaps: planner.TimeMaps{
			Requested: []string{"requested\x1b[2J"},
			Primary:   []string{"primary\nInjectedPrimary"},
			Fallback:  []string{"fallback\rInjectedFallback"},
			BestTier:  "best-tier\x1b[2J",
			Passes: []planner.TierPass{{
				Tier:    "tier\x1b[2J\nInjectedTier",
				Primary: true,
				Comparator: &planner.ComparatorDecision{
					DecisionKeys: []string{"key\x1b[2J"},
				},
			}},
		},
		Blocks: []planner.BlockDecision{{
			Index: 0, Kind: model.BlockFlexible, Start: now, End: now.Add(30 * time.Minute), Slots: 2,
		}},
		Outcome: planner.Outcome{
			Required:  2,
			Shortfall: 2,
			Reason:    "outcome\x1b[2J\nInjectedOutcome",
			BlockedBy: []string{dep.ID},
		},
		Dispositions: []model.Disposition{{
			TaskID: task.ID, BlockIndex: 0, Kind: model.DispositionKind("pinned\x1b[2J"),
		}},
	}}
	busy := calendar.BusyReport{
		WriteCalendar: "write-cal\x1b[2J\nInjectedWrite",
		WriteEvents:   1,
		Sources: []calendar.SourceStatus{{
			CalendarID: "read-cal\x1b[2J\nInjectedRead",
			Status:     "skipped\rInjectedStatus",
		}},
		Warnings: []string{"warning\x1b[2J\nInjectedWarning"},
	}
	scheduled := run.Scheduled{
		Tasks:  tasks,
		Issues: issues,
		Schedule: planner.Schedule{
			Blocks:       blocks,
			Report:       planner.Report{Tasks: report},
			Suggestions:  suggestions,
			Explanations: explanations,
			Decisions:    decisions,
		},
		Busy: busy,
	}
	outcome := run.CheckOutcome{
		Scheduled: scheduled,
		StoodDown: []model.Disposition{{
			TaskID: task.ID, BlockIndex: 0, Kind: model.DispositionStoodDown, Slots: 2,
		}},
		Orphans: []run.Orphan{{
			EventID: "event\x1b[2J\nInjectedEvent",
			TaskID:  task.ID,
			Block:   0,
			Summary: "summary\rInjectedSummary",
		}},
		Provenance: map[string]resolve.TaskProvenance{
			task.ID: {TaskID: task.ID, Properties: []resolve.PropertyProvenance{{
				Property:  "property\x1b[2J",
				Value:     "value\nInjectedValue",
				Source:    "source\rInjectedSource",
				SourceID:  "source-id\tInjectedSourceID",
				Inherited: true,
			}}},
		},
	}
	return outcome, cfg, now
}

func TestCLIHumanOutputEscapesBackendTextBeforeStyling(t *testing.T) {
	outcome, cfg, now := controlCharsFixture()
	task := outcome.Tasks[0]
	decision := outcome.Schedule.Decisions[0]
	provenance := outcome.Provenance[task.ID]
	shortfall := &outcome.Schedule.Report.Tasks[0]
	managed := []calendar.Event{{
		ID:      "managed\x1b[2J\nInjectedManaged",
		Summary: "managed summary\r\nInjectedManagedSummary",
	}}
	spill := &wire.Spillover{Summary: "spill\x1b[2J\nInjectedSpill"}
	gran := 15 * time.Minute

	tests := []struct {
		name   string
		render func(*bytes.Buffer, styler)
	}{
		{
			name: "check",
			render: func(buf *bytes.Buffer, st styler) {
				renderCheckText(buf, outcome, true, st)
			},
		},
		{
			name: "forecast",
			render: func(buf *bytes.Buffer, st styler) {
				renderForecastText(buf, cfg, outcome.Scheduled, managed, now, true, st)
			},
		},
		{
			name: "explain",
			render: func(buf *bytes.Buffer, st styler) {
				renderExplainText(buf, cfg, outcome, task, decision, provenance, shortfall,
					outcome.Issues, []string{task.ID, outcome.Tasks[1].ID}, spill, gran, now, true, st)
			},
		},
		{
			name: "schedule",
			render: func(buf *bytes.Buffer, st styler) {
				schedOutcome := run.ScheduleOutcome{
					Scheduled: outcome.Scheduled,
					Dispositions: []model.Disposition{{
						TaskID: task.ID, BlockIndex: 0, Kind: model.DispositionPinned,
						Start: now, End: now.Add(30 * time.Minute),
					}},
					Writes: []run.WriteOp{
						{Op: "insert", EventID: "insert\x1b[2J\nInjectedInsert", TaskID: task.ID, BlockIndex: 0, Summary: "insert summary\r\nInjectedInsertSummary"},
						{Op: "patch", EventID: "patch\x1b[2J", TaskID: task.ID, BlockIndex: 0, Start: now},
						{Op: "delete", EventID: "delete\x1b[2J\nInjectedDelete"},
					},
					Orphans: []run.Orphan{{
						EventID: "orphan\x1b[2J\nInjectedOrphan",
						TaskID:  task.ID,
						Block:   0,
						Summary: "orphan summary\rInjectedOrphanSummary",
					}},
				}
				renderScheduleText(buf, cfg, schedOutcome, now, true, st)
			},
		},
		{
			name: "refresh",
			render: func(buf *bytes.Buffer, st styler) {
				refresh := run.RefreshOutcome{
					Dispositions: []model.Disposition{{
						TaskID: task.ID, BlockIndex: 0, Kind: model.DispositionStoodDown,
					}},
					Adopted: []store.Binding{{
						BindingKey: store.BindingKey{TaskID: task.ID, BlockIndex: 0},
						EventID:    "adopted\x1b[2J\nInjectedAdopted",
						Start:      now,
						End:        now.Add(30 * time.Minute),
					}},
					Captured: []model.Disposition{{
						TaskID: task.ID, BlockIndex: 0, Kind: model.DispositionStoodDown,
					}},
					Busy: outcome.Busy,
					Conflicts: []run.Conflict{{
						TaskID: task.ID, BlockIndex: 0, EventID: "conflict\x1b[2J\nInjectedConflict",
						Summary: "conflict summary\rInjectedConflictSummary",
					}},
				}
				renderRefreshText(buf, refresh, true, st)
			},
		},
		{
			name: "state",
			render: func(buf *bytes.Buffer, st styler) {
				renderStateText(buf, wire.State{
					SchemaVersion:   wire.StateVersion,
					Path:            "/tmp/state\x1b[2J\nInjectedStatePath",
					WriteCalendarID: "bound\x1b[2J",
					ConfiguredID:    "configured\nInjectedConfigured",
					ResolvedID:      "resolved\rInjectedResolved",
					Status:          "mismatch\x1b[2J",
					LastRunCommand:  "check\nInjectedCommand",
					LastRunCalendar: "run-cal\x1b[2J",
					VerifiedBindings: []wire.StateBindingCheck{{
						TaskID:     task.ID,
						BlockIndex: 0,
						EventID:    "verified\x1b[2J",
						Status:     "missing\nInjectedMissing",
					}},
				}, st)
			},
		},
		{
			name: "sqlite vacuum",
			render: func(buf *bytes.Buffer, st styler) {
				renderSQLiteVacuumText(buf, wire.SQLiteVacuum{
					SchemaVersion: wire.SQLiteVacuumVersion,
					Results: []wire.SQLiteVacuumResult{{
						Name:        "db\x1b[2J\nInjectedDB",
						Path:        "/tmp/tasks\x1b[2J\nInjectedPath",
						BeforeBytes: 10,
						AfterBytes:  5,
					}},
				}, st)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var plain bytes.Buffer
			tt.render(&plain, styler{})
			assertCLINoRawControlExceptNewline(t, plain.String())
			if !strings.Contains(plain.String(), `\x1b[2J`) {
				t.Fatalf("plain output missing visible escaped control:\n%s", plain.String())
			}

			var styled bytes.Buffer
			tt.render(&styled, forceStyler())
			if strings.Contains(styled.String(), "\x1b[2J") || strings.Contains(styled.String(), "\x1b[31m") {
				t.Fatalf("backend control reached terminal raw:\n%q", styled.String())
			}
			if !strings.Contains(styled.String(), `\x1b[2J`) {
				t.Fatalf("styled output missing escaped control text:\n%s", styled.String())
			}
		})
	}
}

func TestCLIPreservesUnicodeMarkdownAndValues(t *testing.T) {
	outcome, _, _ := controlCharsFixture()
	task := outcome.Tasks[0]
	decision := outcome.Schedule.Decisions[0]
	provenance := outcome.Provenance[task.ID]
	shortfall := &outcome.Schedule.Report.Tasks[0]

	var buf bytes.Buffer
	renderExplainText(&buf, config.Config{Calendar: config.Calendar{ID: "cal"}, Scheduling: config.Scheduling{Granularity: "15m", WindowDays: 14, Timezone: "UTC"}},
		outcome, task, decision, provenance, shortfall, outcome.Issues, []string{task.ID}, nil,
		15*time.Minute, time.Date(2026, time.November, 11, 10, 0, 0, 0, time.UTC), true, styler{})
	out := buf.String()
	assertCLINoRawControlExceptNewline(t, out)
	for _, want := range []string{"**Task**", "café 🚀", `\x1b[2J`, `\nInjected`} {
		if !strings.Contains(out, want) {
			t.Fatalf("explain output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "\nInjected") {
		t.Fatalf("control newline added an output row:\n%s", out)
	}
}

func TestCLIJSONSchemaAndRawValuesPreserved(t *testing.T) {
	outcome, cfg, now := controlCharsFixture()
	task := outcome.Tasks[0]
	decision := outcome.Schedule.Decisions[0]
	provenance := outcome.Provenance[task.ID]
	shortfall := &outcome.Schedule.Report.Tasks[0]

	views := []struct {
		name string
		view wire.Payload
	}{
		{name: "check", view: checkView(outcome, true, true)},
		{name: "forecast", view: forecastView(run.ForecastOutcome{
			Scheduled:  outcome.Scheduled,
			Managed:    []calendar.Event{{ID: "managed\x1b[2J", Summary: "managed\nInjected"}},
			Provenance: outcome.Provenance,
		}, true)},
		{name: "schedule", view: scheduleView(run.ScheduleOutcome{
			Scheduled: outcome.Scheduled,
			Dispositions: []model.Disposition{{
				TaskID: task.ID, BlockIndex: 0, Kind: model.DispositionPinned,
			}},
			Writes: []run.WriteOp{{
				Op: "insert", EventID: "event\x1b[2J\nInjected", TaskID: task.ID, BlockIndex: 0,
				Summary: "summary\rInjected", Graph: task.Graph,
			}},
			Orphans: outcome.Orphans,
		}, true)},
		{name: "refresh", view: refreshView(run.RefreshOutcome{
			Dispositions: outcome.StoodDown,
			Adopted: []store.Binding{{
				BindingKey: store.BindingKey{TaskID: task.ID, BlockIndex: 0},
				EventID:    "event\x1b[2J\nInjected", Start: now, End: now.Add(time.Hour),
			}},
			Captured:  outcome.StoodDown,
			Busy:      outcome.Busy,
			Conflicts: []run.Conflict{{TaskID: task.ID, EventID: "conflict\x1b[2J", Summary: "summary\nInjected"}},
		})},
		{name: "explain", view: explainView(explainViewInput{
			decision: decision, task: task, provenance: provenance,
			issues: outcome.Issues, report: shortfall, tasks: outcome.Tasks,
			predecessors: []string{task.ID}, busy: busyView(outcome.Busy),
			now: now, timezone: cfg.Scheduling.Timezone, granularity: cfg.Scheduling.Granularity,
			windowDays: cfg.Scheduling.WindowDays, calendar: true, dispositions: 1,
		})},
	}
	for _, tt := range views {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := printJSON(&buf, tt.view); err != nil {
				t.Fatalf("printJSON: %v", err)
			}
			var decoded map[string]any
			if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
				t.Fatalf("invalid JSON: %v\n%s", err, buf.String())
			}
			if decoded["schema_version"] == nil {
				t.Fatalf("missing schema_version: %s", buf.String())
			}
		})
	}

	raw, err := jsonx.Marshal(checkView(outcome, true, true))
	if err != nil {
		t.Fatal(err)
	}
	var decoded wire.Check
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.SchemaVersion != wire.CheckVersion {
		t.Fatalf("schema_version = %d, want %d", decoded.SchemaVersion, wire.CheckVersion)
	}
	if len(decoded.GraphIssues) != 1 || decoded.GraphIssues[0].Detail != outcome.Issues[0].Detail {
		t.Fatalf("issue detail changed in JSON: %+v", decoded.GraphIssues)
	}
	if len(decoded.Shortfalls) != 1 || decoded.Shortfalls[0].Task != task.Text {
		t.Fatalf("shortfall task changed in JSON: %+v", decoded.Shortfalls)
	}
	if len(decoded.Orphaned) != 1 || decoded.Orphaned[0].EventID != outcome.Orphans[0].EventID {
		t.Fatalf("orphan event id changed in JSON: %+v", decoded.Orphaned)
	}
}

func TestCLIErrorOutputEscapesControls(t *testing.T) {
	conf := "/tmp/lodo\x1b[2J\nInjected.yaml"
	stdout, stderr := &bytes.Buffer{}, &strings.Builder{}
	code := Run([]string{"--config", conf, "check"}, stdout, stderr)
	if code == 0 {
		t.Fatal("missing config unexpectedly succeeded")
	}
	assertCLINoRawControlExceptNewline(t, stderr.String())
	if strings.Contains(stderr.String(), "\x1b[2J") {
		t.Fatalf("stderr emitted raw control: %q", stderr.String())
	}
	if !strings.Contains(stderr.String(), `\x1b[2J`) {
		t.Fatalf("stderr missing escaped config path: %q", stderr.String())
	}
}
