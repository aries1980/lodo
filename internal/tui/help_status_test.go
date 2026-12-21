package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/resolve"
)

func TestHelpOverlayTogglesAndListsKeysForCurrentState(t *testing.T) {
	m := modelForTest(context.Background(), listTestData(), nil)
	next, _ := m.Update(runeKey('?'))
	m = next.(Model)
	if !m.helpOpen {
		t.Fatal("? did not open help overlay")
	}
	view := m.View().Content
	for _, want := range []string{"Help — Tasks", "enter: view selected task", "e: edit", "n: new task", "r: reload", "/: filter", "s: cycle sort", "?: close"} {
		if !strings.Contains(view, want) {
			t.Fatalf("list help missing %q:\n%s", want, view)
		}
	}
	next, _ = m.Update(runeKey('?'))
	m = next.(Model)
	if m.helpOpen || !strings.Contains(m.View().Content, "sort: outline") {
		t.Fatalf("? did not close help: open=%v\n%s", m.helpOpen, m.View().Content)
	}

	next, _ = m.Update(runeKey('?'))
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	if m.helpOpen {
		t.Fatal("esc did not close help overlay")
	}

	next, _ = m.Update(runeKey('?'))
	m = next.(Model)
	next, _ = m.Update(runeKey('j'))
	m = next.(Model)
	if !m.helpOpen {
		t.Fatal("scroll key dismissed help overlay")
	}
	next, _ = m.Update(runeKey('x'))
	m = next.(Model)
	if m.helpOpen {
		t.Fatal("documented key did not dismiss help overlay")
	}

	// View state help.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.state != stateView {
		t.Fatalf("state after enter = %v, want view", m.state)
	}
	next, _ = m.Update(runeKey('?'))
	m = next.(Model)
	view = m.View().Content
	for _, want := range []string{"Help — Task view", "e: edit", "n: new task", "r: reload", "esc/q: back to list"} {
		if !strings.Contains(view, want) {
			t.Fatalf("view help missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "q: quit") {
		t.Fatalf("view help labels q as quit:\n%s", view)
	}
	next, _ = m.Update(runeKey('?'))
	m = next.(Model)
	if m.helpOpen {
		t.Fatal("? did not close view help")
	}

	// Picker state help.
	picker := pagePickerTestModel(t, &modelTestClient{}, "Inbox")
	next, _ = picker.Update(runeKey('?'))
	picker = next.(Model)
	view = picker.View().Content
	for _, want := range []string{"Help — Picker", "type: filter", "pgup/pgdn: page", "enter: select/apply", "esc: clear filter"} {
		if !strings.Contains(view, want) {
			t.Fatalf("picker help missing %q:\n%s", want, view)
		}
	}

	// Failure state help.
	failed := modelForTest(context.Background(), testData(), nil)
	failed.state = stateSaveFailed
	next, _ = failed.Update(runeKey('?'))
	failed = next.(Model)
	if view := failed.View().Content; !strings.Contains(view, "Help — Save failed") || !strings.Contains(view, "s/ctrl+s: retry save") {
		t.Fatalf("save failure help:\n%s", view)
	}
}

func TestViewFooterLabelsQAsBackToList(t *testing.T) {
	data := testData()
	data.Tasks = []model.Task{{ID: "task-1", Text: "Write the note", Duration: 30 * time.Minute}}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	lines := strings.Split(m.View().Content, "\n")
	footer := lines[len(lines)-1]
	if !strings.Contains(footer, "esc/q: back to list") {
		t.Fatalf("view footer missing back hint: %q", footer)
	}
	if strings.Contains(footer, "q: quit") {
		t.Fatalf("view footer labels q as quit: %q", footer)
	}
}

func TestResolvedPropertiesStayInStickyViewFooter(t *testing.T) {
	deadline := model.CivilDate{Year: 2026, Month: 12, Day: 31}
	data := testData()
	data.Tasks = []model.Task{{
		ID: "task-1", Text: "Long task", Graph: "work",
		Duration: 45 * time.Minute, TimeMaps: []string{"deep-work"},
		Priority: model.PriorityA, Deadline: &deadline,
	}}
	data.PageOf = map[string]string{"task-1": "2026-01-01"}
	data.GraphOf = map[string]string{"task-1": "work"}
	data.Provenance = map[string]resolve.TaskProvenance{
		"task-1": {TaskID: "task-1", Properties: []resolve.PropertyProvenance{{
			Property: "time-map", Value: "deep-work", Source: "page", SourceID: "2026-01-01", Inherited: true,
		}}},
	}
	data.Blocks["task-1"].Content = "TODO Long task\n" + strings.Repeat("task line content\n", 40) + "duration:: 45m"
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 10})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)

	view := m.View().Content
	assertViewFits(t, view, 80, 10)
	for _, want := range []string{
		"duration: 45m",
		"time-map: deep-work",
		"priority: A",
		"deadline: 2026-12-31",
		"tab: properties",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("compact summary missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "-- resolved --") || strings.Contains(view, "inherited page") {
		t.Fatalf("compact summary unexpectedly expanded:\n%s", view)
	}
	if strings.Contains(m.viewport.View(), "duration: 45m") {
		t.Fatalf("resolved summary is inside scrollable viewport:\n%s", m.viewport.View())
	}

	m.viewport.GotoBottom()
	view = m.View().Content
	if !strings.Contains(view, "duration: 45m") || !strings.Contains(view, "deadline: 2026-12-31") {
		t.Fatalf("compact summary scrolled away:\n%s", view)
	}
	assertViewFits(t, view, 80, 10)

	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	expanded := next.(Model)
	expandedView := expanded.View().Content
	assertViewFits(t, expandedView, 80, 10)
	for _, want := range []string{"plan-start: —", "plan-end: —"} {
		if !strings.Contains(expandedView, want) {
			t.Fatalf("expanded view missing %q:\n%s", want, expandedView)
		}
	}
	next, _ = expanded.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	scrolled := next.(Model).View().Content
	assertViewFits(t, scrolled, 80, 10)
	for _, want := range []string{
		"time-map: deep-work (inherited page 2026-01-01)",
		"pin: —",
		"depends: —",
	} {
		if !strings.Contains(scrolled, want) {
			t.Fatalf("scrolled expanded view missing %q:\n%s", want, scrolled)
		}
	}
}

func TestFooterForShowsInheritedProvenanceLines(t *testing.T) {
	data := listTestData()
	data.Provenance = map[string]resolve.TaskProvenance{}
	data.Provenance["t2"] = resolve.TaskProvenance{
		TaskID: "t2",
		Properties: []resolve.PropertyProvenance{
			{Property: "time-map", Value: "deep-work", Source: "page", SourceID: "Home", Inherited: true},
			{Property: "priority", Value: "A", Source: "ancestor", SourceID: "parent-1", Inherited: true},
			{Property: "order", Value: "sequential", Source: "page", SourceID: "Home", Inherited: true},
			{Property: "duration", Value: "1h", Source: "direct", Inherited: false},
		},
	}
	want := strings.Join([]string{
		"duration: 1h",
		"time-map: (global default)",
		"priority: A",
		"deadline: 2026-01-15",
		"plan-start: —",
		"plan-end: —",
		"pin: —",
		"depends: —",
		"order: parallel",
		"container: no",
		"time-map: deep-work (inherited page Home)",
		"priority: A (inherited ancestor parent-1)",
		"order: sequential (inherited page Home)",
	}, "\n")
	if got := footerFor("t2", &data); got != want {
		t.Fatalf("footerFor(t2) =\n%q\nwant:\n%q", got, want)
	}
	if got := footerFor("missing", &data); got != "" {
		t.Fatalf("footerFor(missing) = %q, want empty", got)
	}
}

func TestListShowsGraphIssueCountOnlyWhenPresent(t *testing.T) {
	data := listTestData()
	m := modelForTest(context.Background(), data, nil)
	if strings.Contains(m.View().Content, "graph issues:") {
		t.Fatalf("clean list rendered a graph issue count:\n%s", m.View().Content)
	}
	data.Issues = []resolve.Issue{
		{Kind: resolve.IssueUnknownTimeMap, Context: "task t2", Detail: "time-map:: nope"},
		{Kind: resolve.IssueUnknownProperty, Context: "task t2", Detail: "custom:: value"},
	}
	m = modelForTest(context.Background(), data, nil)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 30, Height: 20})
	m = next.(Model)
	view := m.View().Content
	if !strings.Contains(view, "i 2 issues") {
		t.Fatalf("list missing graph issue shortcut count:\n%s", view)
	}
	if strings.Contains(view, resolve.IssueUnknownTimeMap) || strings.Contains(view, resolve.IssueUnknownProperty) {
		t.Fatalf("list must count issues, not list them:\n%s", view)
	}
	for _, line := range strings.Split(view, "\n") {
		if w := lipgloss.Width(line); w > 30 {
			t.Fatalf("issue count line width %d > 30: %q", w, line)
		}
	}
}

func TestViewHeaderShowsTitlePageGraphAndStatus(t *testing.T) {
	data := testData()
	data.Tasks = []model.Task{{ID: "task-1", Text: "Write the note", Graph: "work", Duration: 30 * time.Minute}}
	data.PageOf = map[string]string{"task-1": "2026-01-01"}
	data.GraphOf = map[string]string{"task-1": "work"}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	m.setTransientStatus("reloaded.")
	view := m.View().Content
	for _, want := range []string{"Task: Write the note", "page: 2026-01-01", "graph: work", "reloaded."} {
		if !strings.Contains(view, want) {
			t.Fatalf("view missing %q:\n%s", want, view)
		}
	}
}

func TestViewRerendersAndRewrapsOnResize(t *testing.T) {
	data := testData()
	data.Tasks = []model.Task{{ID: "task-1", Text: "Write the note", Graph: "work", Duration: 30 * time.Minute}}
	data.PageOf = map[string]string{"task-1": "2026-01-01"}
	data.GraphOf = map[string]string{"task-1": "work"}
	data.Blocks["task-1"].Content = "TODO " + strings.Repeat("word ", 30) + "\nduration:: 30m"
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	wide := m.viewport.View()

	next, _ = m.Update(tea.WindowSizeMsg{Width: 30, Height: 20})
	m = next.(Model)
	if m.state != stateView {
		t.Fatalf("resize left view state: %v", m.state)
	}
	narrow := m.viewport.View()
	if wide == narrow {
		t.Fatalf("viewport content did not re-render on resize")
	}
	if !strings.Contains(m.View().Content, "word") {
		t.Fatalf("resized view lost content:\n%s", m.View().Content)
	}
	for _, line := range strings.Split(m.View().Content, "\n") {
		if w := lipgloss.Width(line); w > 30 {
			t.Fatalf("resized view line width %d > 30: %q", w, line)
		}
	}
}

func TestTransientStatusClearsOnNextActionPersistentRemains(t *testing.T) {
	m := modelForTest(context.Background(), listTestData(), nil)
	m.setTransientStatus("saved.")
	next, _ := m.Update(runeKey('j'))
	m = next.(Model)
	if m.status != "" || m.statusPersistent {
		t.Fatalf("transient status survived navigation: %q persistent=%v", m.status, m.statusPersistent)
	}

	m.setTransientStatus(`Added "Write report" to Work / Inbox`)
	next, _ = m.Update(runeKey('s'))
	m = next.(Model)
	if m.status != "" {
		t.Fatalf("added feedback survived sort action: %q", m.status)
	}

	m.setPersistentStatus("reload failed: offline")
	next, _ = m.Update(runeKey('j'))
	m = next.(Model)
	if m.status != "reload failed: offline" || !m.statusPersistent {
		t.Fatalf("persistent error did not survive navigation: %q persistent=%v", m.status, m.statusPersistent)
	}
	if !strings.Contains(m.View().Content, "reload failed: offline") {
		t.Fatalf("persistent error not visible:\n%s", m.View().Content)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	if m.status != "" || m.statusPersistent {
		t.Fatalf("esc did not dismiss list error status: %q persistent=%v", m.status, m.statusPersistent)
	}

	// A real reload failure is persistent and survives navigation; success is transient.
	initial := listTestData()
	m = modelForTest(context.Background(), initial, func(context.Context) (Data, error) {
		return Data{}, errors.New("backend unavailable")
	})
	next, cmd := m.Update(runeKey('r'))
	m = next.(Model)
	next, _ = m.Update(cmd())
	afterFailure := next.(Model)
	if !afterFailure.statusPersistent || !strings.Contains(afterFailure.status, "reload failed") {
		t.Fatalf("reload failure status = %q persistent=%v", afterFailure.status, afterFailure.statusPersistent)
	}
	next, _ = afterFailure.Update(runeKey('j'))
	if next.(Model).status == "" {
		t.Fatal("reload failure status cleared on navigation")
	}
}

func TestViewTransientStatusClearsOnScroll(t *testing.T) {
	data := testData()
	data.Tasks = []model.Task{{ID: "task-1", Text: "Write the note", Duration: 30 * time.Minute}}
	m := modelForTest(context.Background(), data, nil)
	m.state = stateView
	m.selectedID = "task-1"
	m.refreshTaskView()
	m.setTransientStatus("reloaded.")
	if !strings.Contains(m.View().Content, "reloaded.") {
		t.Fatalf("view status missing:\n%s", m.View().Content)
	}
	next, _ := m.Update(runeKey('j'))
	got := next.(Model)
	if got.status != "" {
		t.Fatalf("view transient status survived scroll: %q", got.status)
	}
}

func TestFooterHintsStayWithinTerminalWidthAndShowNewKeys(t *testing.T) {
	for _, width := range []int{16, 20, 30, 40, 60, 80} {
		data := listTestData()
		m := modelForTest(context.Background(), data, nil)
		next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		m = next.(Model)
		lines := strings.Split(m.View().Content, "\n")
		footer := lines[len(lines)-1]
		if w := lipgloss.Width(footer); w > width {
			t.Fatalf("list footer width %d > %d at width %d: %q", w, width, width, footer)
		}
		for _, line := range lines {
			if w := lipgloss.Width(line); w > width {
				t.Fatalf("list view line width %d > %d at width %d: %q", w, width, width, line)
			}
		}
	}
	m := modelForTest(context.Background(), listTestData(), nil)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = next.(Model)
	footer := strings.Split(m.View().Content, "\n")
	last := footer[len(footer)-1]
	for _, want := range []string{"/", "s", "r", "?: help", "q: quit"} {
		if !strings.Contains(last, want) {
			t.Fatalf("list footer missing %q: %q", want, last)
		}
	}

	// Picker, view, and failure hints also fit narrow terminals.
	picker := pagePickerTestModel(t, &modelTestClient{}, "Inbox", "Projects")
	next, _ = picker.Update(tea.WindowSizeMsg{Width: 30, Height: 12})
	picker = next.(Model)
	for _, line := range strings.Split(picker.View().Content, "\n") {
		if w := lipgloss.Width(line); w > 30 {
			t.Fatalf("picker line width %d > 30: %q", w, line)
		}
	}
	viewData := testData()
	viewData.Tasks = []model.Task{{ID: "task-1", Text: "Write the note", Duration: 30 * time.Minute}}
	vm := modelForTest(context.Background(), viewData, nil)
	vm.state = stateView
	vm.selectedID = "task-1"
	vm.refreshTaskView()
	next, _ = vm.Update(tea.WindowSizeMsg{Width: 30, Height: 20})
	vm = next.(Model)
	lines := strings.Split(vm.View().Content, "\n")
	if w := lipgloss.Width(lines[len(lines)-1]); w > 30 {
		t.Fatalf("view footer width %d > 30: %q", w, lines[len(lines)-1])
	}

	failed := modelForTest(context.Background(), testData(), nil)
	failed.state = stateSaveFailed
	failed.setPersistentStatus("save failed: offline")
	next, _ = failed.Update(tea.WindowSizeMsg{Width: 25, Height: 20})
	failed = next.(Model)
	lines = strings.Split(failed.View().Content, "\n")
	if w := lipgloss.Width(lines[len(lines)-1]); w > 25 {
		t.Fatalf("failure footer width %d > 25: %q", w, lines[len(lines)-1])
	}
}
