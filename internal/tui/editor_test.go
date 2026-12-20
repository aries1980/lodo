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

func editorStubModel(t *testing.T, data Data) Model {
	t.Helper()
	return modelForTest(context.Background(), data, nil)
}

func TestSaveCmdNilClientReturnsFailure(t *testing.T) {
	data := testData()
	data.GraphOf["task-1"] = "work"
	data.Sources = []run.Source{{Name: "work", Backend: tasksqlite.Backend, Client: nil}}

	msg, ok := saveCmd(context.Background(), data, "task-1", "TODO Write the note\nduration:: 45m")().(saveFinishedMsg)
	if !ok {
		t.Fatal("saveCmd did not return saveFinishedMsg")
	}
	if msg.err == nil || !strings.Contains(msg.err.Error(), `no task source for graph "work"`) {
		t.Fatalf("save error = %v, want missing source error", msg.err)
	}
}

func TestNewItemSaveFailsWhenAppendBlockReturnsNil(t *testing.T) {
	t.Run("existing page", func(t *testing.T) {
		client := &modelTestClient{appendBlock: func(context.Context, string, string) (*graph.Block, error) {
			return nil, nil
		}}
		data := Data{Sources: []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: client}}}
		msg := newItemSaveCmd(context.Background(), data, "local", "Inbox", false, "TODO New task\nduration:: 30m")().(saveFinishedMsg)
		if msg.err == nil || msg.id != "" {
			t.Fatalf("nil append result = %+v, want failed save", msg)
		}
	})

	t.Run("new page", func(t *testing.T) {
		client := &modelTestClient{
			createPage: func(_ context.Context, name string) (*graph.Page, error) {
				return &graph.Page{Name: name}, nil
			},
			appendBlock: func(context.Context, string, string) (*graph.Block, error) {
				return nil, nil
			},
		}
		data := Data{Sources: []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: client}}}
		msg := newItemSaveCmd(context.Background(), data, "local", "Projects", true, "TODO New task\nduration:: 30m")().(saveFinishedMsg)
		if msg.err == nil || !msg.pageCreated || !strings.Contains(msg.err.Error(), `page "Projects" was created`) {
			t.Fatalf("nil append on new page = %+v, want page-created failure", msg)
		}
	})
}

func TestUnchangedNewTaskEditorIsCleanCancel(t *testing.T) {
	appendCalls := 0
	client := &modelTestClient{appendBlock: func(context.Context, string, string) (*graph.Block, error) {
		appendCalls++
		return &graph.Block{UUID: "should-not-save"}, nil
	}}
	data := Data{
		Sources:      []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: client}},
		Inputs:       map[string]resolve.Input{"local": newItemTestInput("local", "Inbox", "Time Maps")},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := editorStubModel(t, data)
	path := writeTempTask(t, newItemTemplate+"\n# lodo-tui: new task hint\n")
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		return path, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: path, create: req.create}
		}
	}
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if cmd == nil || m.state != stateList || !m.creating {
		t.Fatalf("editor launch: state=%v creating=%v cmd=%v", m.state, m.creating, cmd != nil)
	}
	next, saveCmd := m.Update(cmd())
	got := next.(Model)
	if saveCmd != nil || appendCalls != 0 {
		t.Fatalf("unchanged template saved: cmd=%v appendCalls=%d", saveCmd != nil, appendCalls)
	}
	if got.state != stateList || got.creating || got.newSource != "" || got.newPage != "" || got.issues != nil || got.status != "" {
		t.Fatalf("after clean cancel: state=%v creating=%v source=%q page=%q issues=%v status=%q", got.state, got.creating, got.newSource, got.newPage, got.issues, got.status)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temp file still present: %v", err)
	}
}

func TestUnchangedExistingEditorIsNoOp(t *testing.T) {
	updateCalls, reloadCalls := 0, 0
	client := &modelTestClient{update: func(context.Context, string, string) error {
		updateCalls++
		return nil
	}}
	data := testData()
	data.Tasks = []model.Task{{ID: "task-1", Text: "Write the note", Duration: 30 * time.Minute}}
	data.Sources = []run.Source{{Name: "", Client: client}}
	m := modelForTest(context.Background(), data, func(context.Context) (Data, error) {
		reloadCalls++
		return data, nil
	})
	m.state = stateView
	m.selectedID = "task-1"
	path := writeTempTask(t, "  TODO Write the note\nduration:: 30m\n# lodo-tui: edit hint\n\n")
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		return path, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: path, create: req.create}
		}
	}
	next, cmd := m.Update(runeKey('e'))
	m = next.(Model)
	if cmd == nil {
		t.Fatal("edit key returned no editor command")
	}
	next, saveCmd := m.Update(cmd())
	got := next.(Model)
	if saveCmd != nil || updateCalls != 0 || reloadCalls != 0 {
		t.Fatalf("unchanged edit wrote: saveCmd=%v updates=%d reloads=%d", saveCmd != nil, updateCalls, reloadCalls)
	}
	if got.state != stateView || got.issues != nil || got.status != "" {
		t.Fatalf("after unchanged edit: state=%v issues=%v status=%q", got.state, got.issues, got.status)
	}
	if !strings.Contains(got.View().Content, "Write the note") {
		t.Fatalf("view lost task content:\n%s", got.View().Content)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temp file still present: %v", err)
	}
}

func TestEditorNonZeroExitPreservesChangedDraftAndReopens(t *testing.T) {
	updateCalls := 0
	client := &modelTestClient{update: func(context.Context, string, string) error {
		updateCalls++
		return nil
	}}
	data := testData()
	data.Tasks = []model.Task{{ID: "task-1", Text: "Write the note", Duration: 30 * time.Minute}}
	data.Sources = []run.Source{{Name: "", Client: client}}
	m := modelForTest(context.Background(), data, nil)
	path := writeTempTask(t, "TODO Write revised\nduration:: 45m\n# lodo-tui: hint\n")
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		return path, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: path, err: errors.New("editor exited 1"), create: req.create}
		}
	}
	next, cmd := m.Update(runeKey('e'))
	m = next.(Model)
	if cmd == nil {
		t.Fatal("edit key returned no editor command")
	}
	next, saveCmd := m.Update(cmd())
	got := next.(Model)
	if saveCmd != nil || updateCalls != 0 {
		t.Fatalf("failed editor wrote: saveCmd=%v updates=%d", saveCmd != nil, updateCalls)
	}
	if got.state != stateEditorFailed || got.failure != failureEditor {
		t.Fatalf("state=%v failure=%v, want editor failure", got.state, got.failure)
	}
	if !strings.Contains(got.editedContent, "Write revised") || !strings.Contains(got.editedContent, "duration:: 45m") {
		t.Fatalf("draft not preserved: %q", got.editedContent)
	}
	if strings.Contains(got.editedContent, "lodo-tui:") {
		t.Fatalf("hint leaked into draft: %q", got.editedContent)
	}
	if strings.Contains(got.View().Content, "fix time-map") || strings.Contains(got.View().Content, "t:") {
		t.Fatalf("editor failure offered time-map fix:\n%s", got.View().Content)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temp file still present: %v", err)
	}

	var reopened editorRequest
	m2 := got
	m2.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		reopened = req
		return "", nil
	}
	next, _ = m2.Update(runeKey('e'))
	_ = next
	if reopened.id != "task-1" || reopened.create || !strings.Contains(reopened.content, "Write revised") {
		t.Fatalf("reopen request = %+v", reopened)
	}
}

func TestNewTaskEditorFailurePreservesChangedDraftAndReopens(t *testing.T) {
	data := Data{
		Sources:      []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: &modelTestClient{}}},
		Inputs:       map[string]resolve.Input{"local": newItemTestInput("local", "Inbox", "Time Maps")},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := editorStubModel(t, data)
	path := writeTempTask(t, "TODO Recovered task\nduration:: 20m\n# lodo-tui: hint\n")
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		return path, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: path, err: errors.New("crashed"), create: req.create}
		}
	}
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if cmd == nil {
		t.Fatal("new task editor not launched")
	}
	next, _ = m.Update(cmd())
	got := next.(Model)
	if got.state != stateEditorFailed || got.failure != failureEditor || !got.creating {
		t.Fatalf("state=%v failure=%v creating=%v", got.state, got.failure, got.creating)
	}
	if !strings.Contains(got.editedContent, "Recovered task") {
		t.Fatalf("new task draft not preserved: %q", got.editedContent)
	}
	if strings.Contains(got.View().Content, "fix time-map") {
		t.Fatalf("editor failure offered time-map fix:\n%s", got.View().Content)
	}
	var reopened editorRequest
	got.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		reopened = req
		return "", nil
	}
	_, _ = got.Update(runeKey('e'))
	if !reopened.create || !strings.Contains(reopened.content, "Recovered task") {
		t.Fatalf("reopen request = %+v", reopened)
	}
}
