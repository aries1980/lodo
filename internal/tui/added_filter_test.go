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

func TestAddedTaskHiddenByFilterKeepsIdentityAndEscReveals(t *testing.T) {
	client := &modelTestClient{
		appendBlock: func(_ context.Context, page, content string) (*graph.Block, error) {
			if page != "Inbox" || content != "TODO Write report\nduration:: 45m" {
				t.Fatalf("appended page=%q content=%q, want Inbox / draft", page, content)
			}
			return &graph.Block{UUID: "new-1"}, nil
		},
	}
	input := newItemTestInput("Work", "Inbox", "Time Maps")
	reloadData := Data{
		Sources: []run.Source{{Name: "Work", Backend: tasksqlite.Backend, Client: client}},
		Inputs:  map[string]resolve.Input{"Work": input},
		Tasks: []model.Task{
			{ID: "existing", Text: "Existing task", Graph: "Work", Duration: 30 * time.Minute},
			{ID: "new-1", Text: "Write report", Graph: "Work", Duration: 45 * time.Minute},
		},
		PageOf:       map[string]string{"existing": "Inbox", "new-1": "Inbox"},
		GraphOf:      map[string]string{"existing": "Work", "new-1": "Work"},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	data := Data{
		Sources: reloadData.Sources,
		Inputs:  reloadData.Inputs,
		Tasks: []model.Task{
			{ID: "existing", Text: "Existing task", Graph: "Work", Duration: 30 * time.Minute},
		},
		PageOf:       map[string]string{"existing": "Inbox"},
		GraphOf:      map[string]string{"existing": "Work"},
		Blocks:       map[string]*graph.Block{"existing": {UUID: "existing", Content: "TODO Existing task\nduration:: 30m"}},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, func(context.Context) (Data, error) {
		return reloadData, nil
	})
	path := writeTempTask(t, "TODO Write report\nduration:: 45m")
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		return path, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: path, create: req.create}
		}
	}

	next, _ := m.Update(runeKey('/'))
	m = next.(Model)
	for _, r := range "existing" {
		next, _ = m.Update(runeKey(r))
		m = next.(Model)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if got := strings.Join(visibleIDs(m), ","); got != "existing" {
		t.Fatalf("visible IDs before new task = %s, want existing", got)
	}

	next, _ = m.Update(runeKey('n'))
	m = next.(Model)
	if m.state != statePickPage || m.newSource != "Work" || m.newPage != "" {
		t.Fatalf("state after n = %v source=%q page=%q, want page picker for Work", m.state, m.newSource, m.newPage)
	}
	next, editorCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if editorCmd == nil {
		t.Fatal("new task editor not launched")
	}
	next, saveCmd := m.Update(editorCmd())
	m = next.(Model)
	if saveCmd == nil {
		t.Fatalf("valid new task blocked:\n%s", m.View().Content)
	}
	saveMsg, ok := saveCmd().(saveFinishedMsg)
	if !ok || saveMsg.err != nil || saveMsg.id != "new-1" {
		t.Fatalf("save result = %#v, want success with new-1", saveMsg)
	}
	next, reloadCmd := m.Update(saveMsg)
	m = next.(Model)
	if reloadCmd == nil {
		t.Fatal("save success returned no reload command")
	}
	next, _ = m.Update(reloadCmd())
	m = next.(Model)

	if m.state != stateList || m.listFilter != "existing" {
		t.Fatalf("after reload: state=%v filter=%q, want list with active filter", m.state, m.listFilter)
	}
	if got := strings.Join(visibleIDs(m), ","); got != "existing" {
		t.Fatalf("visible IDs after hidden add = %s, want existing only", got)
	}
	wantStatus := `Added "Write report" to Work / Inbox — hidden by filter; Esc: clear filter`
	if m.status != wantStatus {
		t.Fatalf("status = %q, want %q", m.status, wantStatus)
	}
	if strings.Contains(m.status, "Existing task") {
		t.Fatalf("hidden add feedback named visible row: %q", m.status)
	}
	if m.lastSource != "Work" || m.lastPage != "Inbox" {
		t.Fatalf("last destination = %q/%q, want Work/Inbox", m.lastSource, m.lastPage)
	}
	if m.pendingRevealID != "new-1" {
		t.Fatalf("pending reveal ID = %q, want saved new-1", m.pendingRevealID)
	}
	if _, id, _ := m.taskAtCursor(); id != "existing" || m.selectedID != "existing" {
		t.Fatalf("cursor/selected while hidden = %q/%q, want existing", id, m.selectedID)
	}
	if view := m.View().Content; !strings.Contains(view, wantStatus) {
		t.Fatalf("hidden add feedback not visible:\n%s", view)
	}

	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	if m.listFilter != "" {
		t.Fatalf("filter after esc = %q, want cleared", m.listFilter)
	}
	if m.pendingRevealID != "" {
		t.Fatalf("pending reveal ID after esc = %q, want cleared", m.pendingRevealID)
	}
	if got := strings.Join(visibleIDs(m), ","); got != "existing,new-1" {
		t.Fatalf("visible IDs after esc = %s, want existing,new-1", got)
	}
	if _, id, _ := m.taskAtCursor(); id != "new-1" || m.selectedID != "new-1" {
		t.Fatalf("cursor/selected after esc = %q/%q, want saved new-1", id, m.selectedID)
	}
	if view := m.View().Content; !strings.Contains(view, "Write report") {
		t.Fatalf("revealed task not visible after esc:\n%s", view)
	}
}
