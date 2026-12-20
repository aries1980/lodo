package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
	tasksqlite "github.com/aries1980/lodo/internal/sqlite"
)

func listTestData() Data {
	deadline1 := model.CivilDate{Year: 2026, Month: 1, Day: 15}
	deadline2 := model.CivilDate{Year: 2026, Month: 2, Day: 1}
	tasks := []model.Task{
		{ID: "t1", Text: "Alpha task", Graph: "work", Duration: 30 * time.Minute, Priority: model.PriorityB, Deadline: &deadline2, OutlineOrder: 0},
		{ID: "t2", Text: "Beta report", Graph: "work", Duration: 60 * time.Minute, Priority: model.PriorityA, Deadline: &deadline1, OutlineOrder: 1},
		{ID: "t3", Text: "Gamma write", Graph: "personal", Duration: 90 * time.Minute, Priority: model.PriorityC, OutlineOrder: 2},
		{ID: "t4", Text: "Delta review", Graph: "work", Duration: 15 * time.Minute, Priority: model.PriorityA, Deadline: &deadline1, OutlineOrder: 3},
		{ID: "t5", Text: "Epsilon notes", Graph: "personal", Duration: 30 * time.Minute, OutlineOrder: 4},
	}
	pageOf := map[string]string{
		"t1": "Work", "t2": "Home", "t3": "Inbox", "t4": "Work", "t5": "Inbox",
	}
	blocks := map[string]*graph.Block{}
	graphOf := map[string]string{}
	for _, t := range tasks {
		blocks[t.ID] = &graph.Block{UUID: t.ID, Content: "TODO " + t.Text + "\nduration:: 30m"}
		graphOf[t.ID] = t.Graph
	}
	return Data{
		Tasks:    tasks,
		PageOf:   pageOf,
		GraphOf:  graphOf,
		Blocks:   blocks,
		TimeMaps: []model.TimeMap{{Slug: "deep-work"}},
	}
}

func visibleIDs(m Model) []string {
	tasks := m.visibleTasks()
	ids := make([]string, len(tasks))
	for i, t := range tasks {
		ids[i] = t.ID
	}
	return ids
}

func TestListFilterMatchesTextPageAndGraph(t *testing.T) {
	cases := []struct {
		name  string
		query string
		ids   []string
		count string
	}{
		{name: "text case-insensitive", query: "REPORT", ids: []string{"t2"}, count: "1 of 5"},
		{name: "page", query: "home", ids: []string{"t2"}, count: "1 of 5"},
		{name: "page shared", query: "inbox", ids: []string{"t3", "t5"}, count: "2 of 5"},
		{name: "graph", query: "personal", ids: []string{"t3", "t5"}, count: "2 of 5"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			m := modelForTest(context.Background(), listTestData(), nil)
			next, _ := m.Update(runeKey('/'))
			m = next.(Model)
			if !m.filtering {
				t.Fatal("slash did not start filtering")
			}
			for _, r := range tt.query {
				next, _ = m.Update(runeKey(r))
				m = next.(Model)
			}
			if got := strings.Join(visibleIDs(m), ","); got != strings.Join(tt.ids, ",") {
				t.Fatalf("visible IDs = %s, want %s", got, strings.Join(tt.ids, ","))
			}
			view := m.View().Content
			if !strings.Contains(view, tt.count) || !strings.Contains(view, "filter: "+tt.query) {
				t.Fatalf("filtered header missing count/query:\n%s", view)
			}
			next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
			m = next.(Model)
			if m.filtering || m.listFilter != "" || len(m.visibleTasks()) != 5 {
				t.Fatalf("after esc: filtering=%v filter=%q visible=%d", m.filtering, m.listFilter, len(m.visibleTasks()))
			}
			if strings.Contains(m.View().Content, " of 5") {
				t.Fatalf("filtered count remained after clearing:\n%s", m.View().Content)
			}
		})
	}
}

func TestListFilterKeepsSelectionWhenStillVisibleAndMovesWhenHidden(t *testing.T) {
	m := modelForTest(context.Background(), listTestData(), nil)
	// Move to t2 (Beta report, Home, work).
	next, _ := m.Update(runeKey('j'))
	m = next.(Model)
	if _, id, _ := m.taskAtCursor(); id != "t2" {
		t.Fatalf("cursor task = %q, want t2", id)
	}
	next, _ = m.Update(runeKey('/'))
	m = next.(Model)
	next, _ = m.Update(runeKey('h'))
	m = next.(Model)
	next, _ = m.Update(runeKey('o'))
	m = next.(Model)
	if _, id, _ := m.taskAtCursor(); id != "t2" {
		t.Fatalf("cursor task after visible filter = %q, want t2", id)
	}
	// Clear, move to t2 again, then hide it with a different filter.
	m = modelForTest(context.Background(), listTestData(), nil)
	next, _ = m.Update(runeKey('j'))
	m = next.(Model)
	next, _ = m.Update(runeKey('/'))
	m = next.(Model)
	for _, r := range "gamma" {
		next, _ = m.Update(runeKey(r))
		m = next.(Model)
	}
	if got := strings.Join(visibleIDs(m), ","); got != "t3" {
		t.Fatalf("visible IDs = %s", got)
	}
	if m.table.Cursor() < 0 || m.table.Cursor() >= len(m.visibleTasks()) {
		t.Fatalf("cursor %d out of range for %d visible", m.table.Cursor(), len(m.visibleTasks()))
	}
	_, id, ok := m.taskAtCursor()
	if !ok || id == "t2" {
		t.Fatalf("hidden task still selected: id=%q ok=%v", id, ok)
	}
	if m.selectedID != id {
		t.Fatalf("selectedID = %q, want visible task %q", m.selectedID, id)
	}
}

func TestListFilterEscClearsInOneStepWhenNotEditing(t *testing.T) {
	m := modelForTest(context.Background(), listTestData(), nil)
	next, _ := m.Update(runeKey('/'))
	m = next.(Model)
	for _, r := range "beta" {
		next, _ = m.Update(runeKey(r))
		m = next.(Model)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.filtering || m.listFilter != "beta" {
		t.Fatalf("after enter filter: filtering=%v query=%q", m.filtering, m.listFilter)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	if m.listFilter != "" || len(m.visibleTasks()) != 5 {
		t.Fatalf("esc did not clear active filter: query=%q visible=%d", m.listFilter, len(m.visibleTasks()))
	}
}

func TestListSortModesCycleDeterministicallyAndPreserveCursor(t *testing.T) {
	m := modelForTest(context.Background(), listTestData(), nil)
	if m.sortMode != sortOutline || !strings.Contains(m.View().Content, "sort: outline") {
		t.Fatalf("initial sort=%v view:\n%s", m.sortMode, m.View().Content)
	}
	// Move cursor to t3 (third row).
	next, _ := m.Update(runeKey('j'))
	m = next.(Model)
	next, _ = m.Update(runeKey('j'))
	m = next.(Model)
	if _, id, _ := m.taskAtCursor(); id != "t3" {
		t.Fatalf("cursor task = %q, want t3", id)
	}

	want := []struct {
		mode string
		ids  []string
	}{
		{mode: "deadline", ids: []string{"t2", "t4", "t1", "t3", "t5"}},
		{mode: "priority", ids: []string{"t2", "t4", "t1", "t3", "t5"}},
		{mode: "duration", ids: []string{"t4", "t1", "t5", "t2", "t3"}},
		{mode: "page", ids: []string{"t2", "t3", "t5", "t1", "t4"}},
		{mode: "outline", ids: []string{"t1", "t2", "t3", "t4", "t5"}},
	}
	for _, step := range want {
		next, _ = m.Update(runeKey('s'))
		m = next.(Model)
		if m.sortMode.String() != step.mode {
			t.Fatalf("sort mode = %q, want %q", m.sortMode.String(), step.mode)
		}
		if got := strings.Join(visibleIDs(m), ","); got != strings.Join(step.ids, ",") {
			t.Fatalf("%s order = %s, want %s", step.mode, got, strings.Join(step.ids, ","))
		}
		if _, id, _ := m.taskAtCursor(); id != "t3" {
			t.Fatalf("cursor task after %s sort = %q, want t3", step.mode, id)
		}
		view := m.View().Content
		if !strings.Contains(view, "sort: "+step.mode) || !strings.Contains(view, taskText(m, "t3")) {
			t.Fatalf("%s sort not visible or cursor row missing:\n%s", step.mode, view)
		}
	}
}

func taskText(m Model, id string) string {
	for _, t := range m.data.Tasks {
		if t.ID == id {
			return t.Text
		}
	}
	return ""
}

func TestFilterAndSortComposeAndActionsUseVisibleSelection(t *testing.T) {
	data := listTestData()
	client := &modelTestClient{}
	client.update = func(context.Context, string, string) error { return nil }
	data.Sources = []run.Source{{Name: "work", Backend: tasksqlite.Backend, Client: client}}
	data.Inputs = map[string]resolve.Input{
		"work": newItemTestInput("work", "Inbox", "Time Maps"),
	}
	data.TimeMapsPage = "Time Maps"
	data.Location = time.UTC
	m := modelForTest(context.Background(), data, nil)
	// Filter to work graph tasks t1, t2, t4.
	next, _ := m.Update(runeKey('/'))
	m = next.(Model)
	for _, r := range "work" {
		next, _ = m.Update(runeKey(r))
		m = next.(Model)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if got := strings.Join(visibleIDs(m), ","); got != "t1,t2,t4" {
		t.Fatalf("filtered visible = %s", got)
	}
	// Sort by duration: t4 (15m), t1 (30m), t2 (60m).
	for i := 0; i < 3; i++ {
		next, _ = m.Update(runeKey('s'))
		m = next.(Model)
	}
	if got := strings.Join(visibleIDs(m), ","); got != "t4,t1,t2" {
		t.Fatalf("filtered+sorted visible = %s", got)
	}
	next, _ = m.Update(runeKey('k'))
	m = next.(Model)
	if _, id, _ := m.taskAtCursor(); id != "t4" {
		t.Fatalf("selection before action = %q, want t4", id)
	}

	var editedID string
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		editedID = req.id
		return "", nil
	}
	next, _ = m.Update(runeKey('e'))
	m = next.(Model)
	if editedID != "t4" {
		t.Fatalf("edit opened hidden/wrong task %q, want visible t4", editedID)
	}
	next, _ = m.Update(runeKey('n'))
	m = next.(Model)
	if m.state != statePickPage || m.newSource != "work" {
		t.Fatalf("n from filtered list: state=%v source=%q", m.state, m.newSource)
	}
}

func TestFilterAndSortActionsFromVisibleSelectionEnterView(t *testing.T) {
	m := modelForTest(context.Background(), listTestData(), nil)
	next, _ := m.Update(runeKey('/'))
	m = next.(Model)
	for _, r := range "home" {
		next, _ = m.Update(runeKey(r))
		m = next.(Model)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.state != stateView || m.selectedID != "t2" {
		t.Fatalf("enter opened state=%v selected=%q, want view t2", m.state, m.selectedID)
	}
}
