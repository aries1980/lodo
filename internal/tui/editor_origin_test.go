package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/run"
)

func editOriginTestData() Data {
	data := testData()
	data.Tasks = []model.Task{{ID: "task-1", Text: "View task", Graph: "", Duration: 30 * time.Minute}}
	data.Blocks["task-1"] = &graph.Block{UUID: "task-1", Content: "TODO View task\nduration:: 30m"}
	data.Sources = []run.Source{{Name: "", Client: &modelTestClient{}}}
	return data
}

func viewOriginEditModel(t *testing.T, editor editorFunc) Model {
	t.Helper()
	m := modelForTest(context.Background(), editOriginTestData(), nil)
	m.state = stateView
	m.selectedID = "task-1"
	m.refreshTaskView()
	m.ops.editor = editor
	return m
}

func TestEditFromViewDiscardReturnsToView(t *testing.T) {
	cases := []struct {
		name   string
		path   string
		err    error
		expect state
	}{
		{name: "validation failure", path: "TODO View task\nduration:: banana", expect: stateInvalid},
		{name: "editor failure", path: "TODO View task\nduration:: 45m", err: errors.New("crashed"), expect: stateEditorFailed},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			path := writeTempTask(t, tt.path)
			m := viewOriginEditModel(t, func(req editorRequest) (string, tea.Cmd) {
				return path, func() tea.Msg {
					return editorFinishedMsg{id: req.id, path: path, err: tt.err, create: req.create}
				}
			})
			next, cmd := m.Update(runeKey('e'))
			if cmd == nil {
				t.Fatal("edit key returned no editor command")
			}
			next, _ = next.(Model).Update(cmd())
			failed := next.(Model)
			if failed.state != tt.expect || failed.editOrigin != stateView {
				t.Fatalf("state=%v origin=%v, want %v from view", failed.state, failed.editOrigin, tt.expect)
			}
			next, _ = failed.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
			got := next.(Model)
			if got.state != stateView || got.selectedID != "task-1" || got.editedContent != "" || got.issues != nil {
				t.Fatalf("discard from view: state=%v selected=%q draft=%q issues=%v", got.state, got.selectedID, got.editedContent, got.issues)
			}
			if !strings.Contains(got.View().Content, "View task") {
				t.Fatalf("restored view lost task content:\n%s", got.View().Content)
			}
		})
	}
}

func TestEditFromViewValidationReEditThenDiscardReturnsToView(t *testing.T) {
	path := writeTempTask(t, "TODO View task\nduration:: banana")
	m := viewOriginEditModel(t, func(req editorRequest) (string, tea.Cmd) {
		return path, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: path, create: req.create}
		}
	})
	next, cmd := m.Update(runeKey('e'))
	next, _ = next.(Model).Update(cmd())
	invalid := next.(Model)
	if invalid.state != stateInvalid {
		t.Fatalf("state = %v, want invalid", invalid.state)
	}
	unchangedPath := writeTempTask(t, "TODO View task\nduration:: banana")
	invalid.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		return unchangedPath, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: unchangedPath, create: req.create}
		}
	}
	next, cmd = invalid.Update(runeKey('e'))
	if cmd == nil {
		t.Fatal("re-edit returned no command")
	}
	next, _ = next.(Model).Update(cmd())
	again := next.(Model)
	if again.state != stateInvalid || again.editOrigin != stateView {
		t.Fatalf("unchanged re-edit: state=%v origin=%v", again.state, again.editOrigin)
	}
	next, _ = again.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if got := next.(Model); got.state != stateView || got.selectedID != "task-1" || got.editedContent != "" {
		t.Fatalf("discard after re-edit: state=%v selected=%q draft=%q", got.state, got.selectedID, got.editedContent)
	}
}

func TestEditFromListDiscardStillReturnsToList(t *testing.T) {
	path := writeTempTask(t, "TODO View task\nduration:: banana")
	m := modelForTest(context.Background(), editOriginTestData(), nil)
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		return path, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: path, create: req.create}
		}
	}
	next, cmd := m.Update(runeKey('e'))
	if cmd == nil {
		t.Fatal("edit key returned no editor command")
	}
	next, _ = next.(Model).Update(cmd())
	invalid := next.(Model)
	if invalid.state != stateInvalid || invalid.editOrigin != stateList {
		t.Fatalf("state=%v origin=%v, want invalid from list", invalid.state, invalid.editOrigin)
	}
	next, _ = invalid.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if got := next.(Model); got.state != stateList || got.editedContent != "" {
		t.Fatalf("discard from list: state=%v draft=%q", got.state, got.editedContent)
	}
}

func TestEditFromViewOriginSurvivesReEditAndSaveFailure(t *testing.T) {
	updateCalls := 0
	data := editOriginTestData()
	data.Sources = []run.Source{{Name: "", Client: &modelTestClient{update: func(context.Context, string, string) error {
		updateCalls++
		return nil
	}}}}
	reloaded := editOriginTestData()
	reloaded.Blocks["task-1"].Content = "TODO View task\nduration:: 45m"
	m := modelForTest(context.Background(), data, func(context.Context) (Data, error) {
		return reloaded, nil
	})
	m.ops.fetchBlock = func(_ context.Context, data Data, id string) (string, bool, error) {
		return data.Blocks[id].Content, true, nil
	}
	m.ops.saveEdited = func(_ context.Context, _ Data, id, content string) tea.Cmd {
		return func() tea.Msg {
			return saveFinishedMsg{id: id, content: content, err: errors.New("offline")}
		}
	}
	m.state = stateView
	m.selectedID = "task-1"
	m.refreshTaskView()
	path := writeTempTask(t, "TODO View task\nduration:: 45m")
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		return path, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: path, create: req.create}
		}
	}
	next, cmd := m.Update(runeKey('e'))
	next, saveCmd := next.(Model).Update(cmd())
	if saveCmd == nil {
		t.Fatal("valid edit returned no save command")
	}
	next, _ = next.(Model).Update(saveCmd())
	failed := next.(Model)
	if failed.state != stateSaveFailed || failed.editOrigin != stateView {
		t.Fatalf("state=%v origin=%v, want save-failed from view", failed.state, failed.editOrigin)
	}

	unchangedPath := writeTempTask(t, "TODO View task\nduration:: 45m\n# lodo-tui: hint")
	failed.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		return unchangedPath, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: unchangedPath, create: req.create}
		}
	}
	next, cmd = failed.Update(runeKey('e'))
	if cmd == nil {
		t.Fatal("re-edit from save failure returned no command")
	}
	next, _ = next.(Model).Update(cmd())
	again := next.(Model)
	if again.state != stateSaveFailed {
		t.Fatalf("unchanged re-edit from save failure: state=%v, want save-failed", again.state)
	}
	next, _ = again.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	got := next.(Model)
	if got.state != stateView || got.selectedID != "task-1" || updateCalls != 0 {
		t.Fatalf("discard save failure: state=%v selected=%q updates=%d", got.state, got.selectedID, updateCalls)
	}
}

func TestEditFromViewConflictDiscardAndReloadReturnToView(t *testing.T) {
	data := editOriginTestData()
	updated := editOriginTestData()
	updated.Blocks["task-1"].Content = "TODO View task\nduration:: 60m"
	reloadCalls := 0
	m := modelForTest(context.Background(), data, func(context.Context) (Data, error) {
		reloadCalls++
		return updated, nil
	})
	m.ops.fetchBlock = func(context.Context, Data, string) (string, bool, error) {
		return "TODO View task\nduration:: 60m", true, nil
	}
	m.state = stateView
	m.selectedID = "task-1"
	m.refreshTaskView()
	conflictFromView := func(t *testing.T, base Model) Model {
		t.Helper()
		path := writeTempTask(t, "TODO View task\nduration:: 45m")
		base.ops.editor = func(req editorRequest) (string, tea.Cmd) {
			return path, func() tea.Msg {
				return editorFinishedMsg{id: req.id, path: path, create: req.create}
			}
		}
		next, cmd := base.Update(runeKey('e'))
		if cmd == nil {
			t.Fatal("edit key returned no editor command")
		}
		next, saveCmd := next.(Model).Update(cmd())
		if saveCmd == nil {
			t.Fatal("valid edit returned no save command")
		}
		next, _ = next.(Model).Update(saveCmd())
		conflict := next.(Model)
		if conflict.state != stateConflict || conflict.editOrigin != stateView {
			t.Fatalf("state=%v origin=%v, want conflict from view", conflict.state, conflict.editOrigin)
		}
		return conflict
	}

	conflict := conflictFromView(t, m)
	next, _ := conflict.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	got := next.(Model)
	if got.state != stateView || got.selectedID != "task-1" || got.editedContent != "" {
		t.Fatalf("discard conflict from view: state=%v selected=%q draft=%q", got.state, got.selectedID, got.editedContent)
	}

	conflict = conflictFromView(t, m)
	next, cmd := conflict.Update(runeKey('r'))
	if cmd == nil {
		t.Fatal("conflict reload returned no command")
	}
	next, _ = next.(Model).Update(cmd())
	after := next.(Model)
	if after.state != stateView || after.selectedID != "task-1" || reloadCalls != 1 {
		t.Fatalf("conflict reload from view: state=%v selected=%q reloads=%d", after.state, after.selectedID, reloadCalls)
	}
	if !strings.Contains(after.View().Content, "duration:: 60m") {
		t.Fatalf("view not refreshed after conflict reload:\n%s", after.View().Content)
	}
}
