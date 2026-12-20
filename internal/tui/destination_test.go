package tui

import (
	"context"
	"errors"
	"os"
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

func destinationModel(t *testing.T, tasks []model.Task, pageOf map[string]string, lastSource, lastPage string) Model {
	t.Helper()
	data := Data{
		Sources: []run.Source{
			{Name: "local", Backend: tasksqlite.Backend, Client: &modelTestClient{}},
			{Name: "work", Backend: tasksqlite.Backend, Client: &modelTestClient{}},
		},
		Inputs: map[string]resolve.Input{
			"local": newItemTestInput("local", "Inbox", "Projects", "Time Maps"),
			"work":  newItemTestInput("work", "Home", "Work", "Time Maps"),
		},
		Tasks:        tasks,
		PageOf:       pageOf,
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	m.lastSource = lastSource
	m.lastPage = lastPage
	return m
}

func viewOriginNewTaskModel(t *testing.T, editor func(editorRequest) (string, tea.Cmd)) Model {
	t.Helper()
	data := Data{
		Sources: []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: &modelTestClient{}}},
		Inputs: map[string]resolve.Input{
			"local": newItemTestInput("local", "Inbox", "Projects", "Time Maps"),
		},
		Tasks:        []model.Task{{ID: "task-1", Text: "View task", Graph: "local", Duration: 30 * time.Minute}},
		PageOf:       map[string]string{"task-1": "Projects"},
		Blocks:       map[string]*graph.Block{"task-1": {UUID: "task-1", Content: "TODO View task\nduration:: 30m"}},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	m.state = stateView
	m.selectedID = "task-1"
	m.selectedTask = data.Tasks[0]
	m.refreshTaskView()
	m.ops.editor = editor
	return m
}

func launchNewTaskFromView(t *testing.T, m Model) Model {
	t.Helper()
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	if m.state != statePickPage {
		t.Fatalf("state after n = %v, want pick-page", m.state)
	}
	next, editorCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if editorCmd == nil {
		t.Fatal("new task editor not launched")
	}
	next, _ = m.Update(editorCmd())
	return next.(Model)
}

func TestNewTaskPreselectsSelectedTaskSourceAndPage(t *testing.T) {
	m := destinationModel(t,
		[]model.Task{{ID: "task-1", Text: "Selected task", Graph: "work", Duration: 30 * time.Minute}},
		map[string]string{"task-1": "Work"}, "local", "Inbox")
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	if m.state != statePickSource {
		t.Fatalf("state after n = %v, want source picker", m.state)
	}
	if got := m.picker.values[m.picker.cursor]; got != "work" {
		t.Fatalf("preselected source = %q, want work (values=%#v cursor=%d)", got, m.picker.values, m.picker.cursor)
	}
	if !strings.Contains(m.View().Content, "New task -> work / …") {
		t.Fatalf("source picker breadcrumb missing:\n%s", m.View().Content)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.state != statePickPage || m.newSource != "work" {
		t.Fatalf("state/source after pick = %v/%q", m.state, m.newSource)
	}
	if got := m.picker.values[m.picker.cursor]; got != "Work" {
		t.Fatalf("preselected page = %q, want Work (values=%#v cursor=%d)", got, m.picker.values, m.picker.cursor)
	}
	if view := m.View().Content; !strings.Contains(view, "New task -> work / Work") {
		t.Fatalf("page picker breadcrumb missing:\n%s", view)
	}
	var got editorRequest
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		got = req
		return "", nil
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if got.target != "work / Work" || !got.create || m.newPage != "Work" || m.newPageNew {
		t.Fatalf("editor request target=%q create=%v page=%q new=%v", got.target, got.create, m.newPage, m.newPageNew)
	}
}

func TestNewTaskFallsBackToLastUsedDestination(t *testing.T) {
	m := destinationModel(t, nil, nil, "local", "Projects")
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	if m.state != statePickSource {
		t.Fatalf("state after n = %v, want source picker", m.state)
	}
	if got := m.picker.values[m.picker.cursor]; got != "local" {
		t.Fatalf("preselected fallback source = %q, want local", got)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.state != statePickPage || m.picker.values[m.picker.cursor] != "Projects" {
		t.Fatalf("preselected fallback page: state=%v values=%#v cursor=%d", m.state, m.picker.values, m.picker.cursor)
	}
}

func TestNewTaskFromViewIsAllowedAndPreselects(t *testing.T) {
	data := Data{
		Sources: []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: &modelTestClient{}}},
		Inputs: map[string]resolve.Input{
			"local": newItemTestInput("local", "Inbox", "Projects", "Time Maps"),
		},
		Tasks:        []model.Task{{ID: "task-1", Text: "View task", Graph: "local", Duration: 30 * time.Minute}},
		PageOf:       map[string]string{"task-1": "Projects"},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	m.state = stateView
	m.selectedID = "task-1"
	m.selectedTask = data.Tasks[0]
	m.refreshTaskView()
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	if m.state != statePickPage || m.newSource != "local" {
		t.Fatalf("n from view: state=%v source=%q", m.state, m.newSource)
	}
	if got := m.picker.values[m.picker.cursor]; got != "Projects" {
		t.Fatalf("preselected page from view = %q, want Projects", got)
	}
	// Cancelling the page picker returns to the view.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	if m.state != stateView || m.selectedID != "task-1" {
		t.Fatalf("cancel new from view: state=%v selected=%q", m.state, m.selectedID)
	}
}

func TestNewTaskFromViewUnchangedEditorReturnsToView(t *testing.T) {
	path := writeTempTask(t, newItemTemplate+"\n# lodo-tui: new task hint\n")
	m := viewOriginNewTaskModel(t, func(req editorRequest) (string, tea.Cmd) {
		return path, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: path, create: req.create}
		}
	})
	got := launchNewTaskFromView(t, m)
	if got.state != stateView || got.selectedID != "task-1" || got.creating {
		t.Fatalf("unchanged new from view: state=%v selected=%q creating=%v", got.state, got.selectedID, got.creating)
	}
	if !strings.Contains(got.View().Content, "View task") {
		t.Fatalf("restored view lost task content:\n%s", got.View().Content)
	}
}

func TestNewTaskFromViewDiscardReturnsToView(t *testing.T) {
	path := writeTempTask(t, "TODO Broken task\nduration:: banana")
	m := viewOriginNewTaskModel(t, func(req editorRequest) (string, tea.Cmd) {
		return path, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: path, create: req.create}
		}
	})
	invalid := launchNewTaskFromView(t, m)
	if invalid.state != stateInvalid || !invalid.creating || invalid.selectedID != "task-1" {
		t.Fatalf("invalid new from view: state=%v creating=%v selected=%q", invalid.state, invalid.creating, invalid.selectedID)
	}
	next, _ := invalid.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	got := next.(Model)
	if got.state != stateView || got.selectedID != "task-1" || got.creating {
		t.Fatalf("discard new from view: state=%v selected=%q creating=%v", got.state, got.selectedID, got.creating)
	}
	if !strings.Contains(got.View().Content, "View task") {
		t.Fatalf("restored view lost task content:\n%s", got.View().Content)
	}
}

func TestNewTaskFromViewEditorFailureDiscardReturnsToView(t *testing.T) {
	path := writeTempTask(t, "TODO Changed task\nduration:: 30m")
	m := viewOriginNewTaskModel(t, func(req editorRequest) (string, tea.Cmd) {
		return path, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: path, err: errors.New("crashed"), create: req.create}
		}
	})
	failed := launchNewTaskFromView(t, m)
	if failed.state != stateEditorFailed || !failed.creating || failed.selectedID != "task-1" {
		t.Fatalf("editor failure new from view: state=%v creating=%v selected=%q", failed.state, failed.creating, failed.selectedID)
	}
	next, _ := failed.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	got := next.(Model)
	if got.state != stateView || got.selectedID != "task-1" || got.creating {
		t.Fatalf("discard failure from view: state=%v selected=%q creating=%v", got.state, got.selectedID, got.creating)
	}
	if !strings.Contains(got.View().Content, "View task") {
		t.Fatalf("restored view lost task content:\n%s", got.View().Content)
	}
}

func TestNewTaskBreadcrumbAndEditorHintTarget(t *testing.T) {
	var editorReq editorRequest
	client := &modelTestClient{}
	data := Data{
		Sources:      []run.Source{{Name: "Work", Backend: tasksqlite.Backend, Client: client}},
		Inputs:       map[string]resolve.Input{"Work": newItemTestInput("Work", "Inbox", "Time Maps")},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		editorReq = req
		return "", nil
	}
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	if view := m.View().Content; !strings.Contains(view, "New task -> Work / Inbox") {
		t.Fatalf("page picker breadcrumb missing:\n%s", view)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if editorReq.target != "Work / Inbox" || !editorReq.create {
		t.Fatalf("editor request = %+v", editorReq)
	}

	path, _ := editorCmdFor(editorRequest{content: newItemTemplate, create: true, target: "Work / Inbox"})
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "# lodo-tui: new task in Work / Inbox") {
		t.Fatalf("editor hint file missing target line:\n%s", raw)
	}
	if strings.Contains(stripHintLines(string(raw)), "lodo-tui:") {
		t.Fatalf("hint line not stripped:\n%s", stripHintLines(string(raw)))
	}
	_ = os.Remove(path)
	m.pendingTmp = ""

	invalidPath := writeTempTask(t, "TODO Task\nduration:: 30m\ntime-map:: nope\n# lodo-tui: new task in Work / Inbox")
	next, saveCmd := m.Update(editorFinishedMsg{path: invalidPath, create: true})
	m = next.(Model)
	if saveCmd != nil || m.state != stateInvalid {
		t.Fatalf("unknown time-map: state=%v cmd=%v", m.state, saveCmd != nil)
	}
	if view := m.View().Content; !strings.Contains(view, "New task -> Work / Inbox") || !strings.Contains(view, "Validation failed") {
		t.Fatalf("validation breadcrumb missing:\n%s", view)
	}
	next, _ = m.Update(runeKey('t'))
	m = next.(Model)
	if m.state != stateFixMap {
		t.Fatalf("state after t = %v, want fix-map", m.state)
	}
	if view := m.View().Content; !strings.Contains(view, "New task -> Work / Inbox") {
		t.Fatalf("time-map fix breadcrumb missing:\n%s", view)
	}
	m.ops.saveNew = func(context.Context, Data, string, string, bool, string) tea.Cmd {
		return func() tea.Msg {
			return saveFinishedMsg{content: "TODO Task\nduration:: 30m", err: errors.New("backend offline")}
		}
	}
	next, saveCmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if saveCmd == nil || m.state != stateSaving {
		t.Fatalf("time-map fix did not save: state=%v cmd=%v", m.state, saveCmd != nil)
	}
	next, _ = m.Update(saveCmd())
	m = next.(Model)
	if m.state != stateSaveFailed {
		t.Fatalf("state after save error = %v, want save-failed", m.state)
	}
	if view := m.View().Content; !strings.Contains(view, "New task -> Work / Inbox") || !strings.Contains(view, "Save failed") {
		t.Fatalf("save failure breadcrumb missing:\n%s", view)
	}
}

func TestNewTaskSuccessFeedbackNamesTaskAndDestination(t *testing.T) {
	var appendedPage, appendedContent string
	client := &modelTestClient{
		appendBlock: func(_ context.Context, page, content string) (*graph.Block, error) {
			appendedPage = page
			appendedContent = content
			return &graph.Block{UUID: "new-1"}, nil
		},
	}
	reloadData := Data{
		Sources: []run.Source{{Name: "Work", Backend: tasksqlite.Backend, Client: client}},
		Inputs: map[string]resolve.Input{
			"Work": newItemTestInput("Work", "Inbox", "Time Maps"),
		},
		Tasks: []model.Task{
			{ID: "existing", Text: "Existing task", Graph: "Work", Duration: 15 * time.Minute},
			{ID: "new-1", Text: "Write report", Graph: "Work", Duration: 45 * time.Minute},
		},
		PageOf:       map[string]string{"existing": "Inbox", "new-1": "Inbox"},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	data := Data{
		Sources:      reloadData.Sources,
		Inputs:       reloadData.Inputs,
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, func(context.Context) (Data, error) {
		return reloadData, nil
	})
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		path := writeTempTask(t, "TODO Write report\nduration:: 45m")
		return path, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: path, create: req.create}
		}
	}
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	next, editorCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if editorCmd == nil {
		t.Fatal("editor not launched")
	}
	next, saveCmd := m.Update(editorCmd())
	m = next.(Model)
	if saveCmd == nil {
		t.Fatalf("valid new task blocked:\n%s", m.View().Content)
	}
	saveMsg := saveCmd().(saveFinishedMsg)
	if saveMsg.err != nil || saveMsg.id != "new-1" {
		t.Fatalf("save message = %+v", saveMsg)
	}
	next, reloadCmd := m.Update(saveMsg)
	m = next.(Model)
	if reloadCmd == nil {
		t.Fatal("save success returned no reload command")
	}
	next, _ = m.Update(reloadCmd())
	m = next.(Model)
	if appendedPage != "Inbox" || appendedContent != "TODO Write report\nduration:: 45m" {
		t.Fatalf("appended page=%q content=%q", appendedPage, appendedContent)
	}
	wantStatus := `Added "Write report" to Work / Inbox`
	if m.status != wantStatus {
		t.Fatalf("status = %q, want %q", m.status, wantStatus)
	}
	if _, id, _ := m.taskAtCursor(); id != "new-1" || m.selectedID != "new-1" {
		t.Fatalf("cursor/selected after create = %q/%q, want new-1", id, m.selectedID)
	}
	if m.lastSource != "Work" || m.lastPage != "Inbox" {
		t.Fatalf("last destination = %q/%q, want Work/Inbox", m.lastSource, m.lastPage)
	}
	if !strings.Contains(m.View().Content, wantStatus) {
		t.Fatalf("success feedback not visible:\n%s", m.View().Content)
	}
}
