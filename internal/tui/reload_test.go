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
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
	tasksqlite "github.com/aries1980/lodo/internal/sqlite"
)

func TestManualReloadFromListPreservesCursorAndShowsProgress(t *testing.T) {
	initial := listTestData()
	updated := listTestData()
	updated.Tasks[1].Text = "Beta updated"
	reloads := 0
	m := modelForTest(context.Background(), initial, func(context.Context) (Data, error) {
		reloads++
		return updated, nil
	})
	next, _ := m.Update(runeKey('j'))
	m = next.(Model)
	if _, id, _ := m.taskAtCursor(); id != "t2" {
		t.Fatalf("cursor before reload = %q, want t2", id)
	}
	next, cmd := m.Update(runeKey('r'))
	loading := next.(Model)
	if loading.state != stateSaving || loading.status != "reloading…" || cmd == nil {
		t.Fatalf("reload start: state=%v status=%q cmd=%v", loading.state, loading.status, cmd != nil)
	}
	if view := loading.View().Content; !strings.Contains(view, "reloading") || !strings.Contains(view, loading.spinner.View()) {
		t.Fatalf("reloading progress not shown:\n%s", view)
	}
	msg, ok := cmd().(reloadedMsg)
	if !ok || msg.err != nil {
		t.Fatalf("reload result = %#v", msg)
	}
	next, _ = loading.Update(msg)
	after := next.(Model)
	if after.state != stateList || reloads != 1 {
		t.Fatalf("state after reload = %v reloads=%d", after.state, reloads)
	}
	if after.status != "reloaded." {
		t.Fatalf("status after reload = %q", after.status)
	}
	if _, id, _ := after.taskAtCursor(); id != "t2" {
		t.Fatalf("cursor after reload = %q, want t2", id)
	}
	if after.data.Tasks[1].Text != "Beta updated" {
		t.Fatalf("data not refreshed: %+v", after.data.Tasks[1])
	}
	if !strings.Contains(after.View().Content, "Beta updated") {
		t.Fatalf("refreshed data not rendered:\n%s", after.View().Content)
	}
}

func TestManualReloadFromViewRefreshesView(t *testing.T) {
	initial := testData()
	initial.Tasks = []model.Task{{ID: "task-1", Text: "Write the note", Duration: 30 * time.Minute}}
	updated := testData()
	updated.Tasks = []model.Task{{ID: "task-1", Text: "Write the note updated", Duration: 30 * time.Minute}}
	updated.Blocks["task-1"].Content = "TODO Write the note updated\nduration:: 30m"
	m := modelForTest(context.Background(), initial, func(context.Context) (Data, error) {
		return updated, nil
	})
	m.state = stateView
	m.selectedID = "task-1"
	m.selectedTask = initial.Tasks[0]
	m.refreshTaskView()
	next, cmd := m.Update(runeKey('r'))
	loading := next.(Model)
	if loading.state != stateSaving || cmd == nil {
		t.Fatalf("reload from view did not start: state=%v cmd=%v", loading.state, cmd != nil)
	}
	msg := cmd().(reloadedMsg)
	if msg.err != nil {
		t.Fatalf("reload error = %v", msg.err)
	}
	next, _ = loading.Update(msg)
	after := next.(Model)
	if after.state != stateView || after.selectedID != "task-1" {
		t.Fatalf("after view reload: state=%v selected=%q", after.state, after.selectedID)
	}
	if !strings.Contains(after.View().Content, "Write the note updated") {
		t.Fatalf("view not refreshed after reload:\n%s", after.View().Content)
	}
	if after.status != "reloaded." {
		t.Fatalf("status = %q, want reloaded.", after.status)
	}
}

func TestManualReloadFailureKeepsDataAndSelection(t *testing.T) {
	initial := listTestData()
	m := modelForTest(context.Background(), initial, func(context.Context) (Data, error) {
		return Data{}, errors.New("backend unavailable")
	})
	next, _ := m.Update(runeKey('j'))
	m = next.(Model)
	next, cmd := m.Update(runeKey('r'))
	loading := next.(Model)
	if cmd == nil {
		t.Fatal("reload returned no command")
	}
	msg := cmd().(reloadedMsg)
	if msg.err == nil {
		t.Fatal("reload unexpectedly succeeded")
	}
	next, _ = loading.Update(msg)
	after := next.(Model)
	if after.state != stateList {
		t.Fatalf("state after manual reload failure = %v, want list", after.state)
	}
	if len(after.data.Tasks) != len(initial.Tasks) {
		t.Fatalf("data lost on reload failure: tasks=%d want %d", len(after.data.Tasks), len(initial.Tasks))
	}
	if _, id, _ := after.taskAtCursor(); id != "t2" {
		t.Fatalf("selection lost on reload failure: %q, want t2", id)
	}
	if !strings.Contains(after.status, "reload failed") || !strings.Contains(after.status, "backend unavailable") {
		t.Fatalf("reload failure status = %q", after.status)
	}
	if !strings.Contains(after.View().Content, "Beta report") {
		t.Fatalf("current data not visible after reload failure:\n%s", after.View().Content)
	}
}

func TestManualReloadFailureFromViewKeepsView(t *testing.T) {
	data := testData()
	data.Tasks = []model.Task{{ID: "task-1", Text: "Write the note", Duration: 30 * time.Minute}}
	m := modelForTest(context.Background(), data, func(context.Context) (Data, error) {
		return Data{}, errors.New("offline")
	})
	m.state = stateView
	m.selectedID = "task-1"
	m.refreshTaskView()
	next, cmd := m.Update(runeKey('r'))
	msg := cmd().(reloadedMsg)
	next, _ = next.Update(msg)
	after := next.(Model)
	if after.state != stateView || after.selectedID != "task-1" {
		t.Fatalf("view state after failure: state=%v selected=%q", after.state, after.selectedID)
	}
	if !strings.Contains(after.status, "reload failed") {
		t.Fatalf("status = %q", after.status)
	}
	if !strings.Contains(after.View().Content, "Write the note") {
		t.Fatalf("view content lost:\n%s", after.View().Content)
	}
}

func TestStaleEditBlocksSaveAndOverwriteWritesDraft(t *testing.T) {
	updateCalls := 0
	var savedContent string
	client := &modelTestClient{update: func(_ context.Context, id, content string) error {
		updateCalls++
		savedContent = content
		return nil
	}}
	data := testData()
	data.Tasks = []model.Task{{ID: "task-1", Text: "Write the note", Duration: 30 * time.Minute}}
	data.Sources = []run.Source{{Name: "", Client: client}}
	fetchCalls := 0
	m := modelForTest(context.Background(), data, nil)
	m.ops.fetchBlock = func(context.Context, Data, string) (string, bool, error) {
		fetchCalls++
		return "TODO Write the note\nduration:: 60m", true, nil
	}
	path := writeTempTask(t, "TODO Write the note\nduration:: 45m")
	next, cmd := m.Update(editorFinishedMsg{id: "task-1", path: path})
	if cmd == nil {
		t.Fatal("valid edit returned no guarded save command")
	}
	msg, ok := cmd().(staleWriteMsg)
	if !ok {
		t.Fatalf("save command returned %T, want staleWriteMsg", cmd())
	}
	if msg.remote != "TODO Write the note\nduration:: 60m" || msg.loaded != "TODO Write the note\nduration:: 30m" {
		t.Fatalf("stale message = %+v", msg)
	}
	next, _ = next.Update(msg)
	conflict := next.(Model)
	if conflict.state != stateConflict || updateCalls != 0 {
		t.Fatalf("state=%v updateCalls=%d, want conflict with no write", conflict.state, updateCalls)
	}
	view := conflict.View().Content
	for _, want := range []string{"Remote content changed", "duration:: 45m", "duration:: 60m", "overwrite", "reload/discard", "re-edit"} {
		if !strings.Contains(view, want) {
			t.Fatalf("conflict view missing %q:\n%s", want, view)
		}
	}
	var reopened editorRequest
	conflict.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		reopened = req
		return "", nil
	}
	_, _ = conflict.Update(runeKey('e'))
	if reopened.id != "task-1" || !strings.Contains(reopened.content, "duration:: 45m") {
		t.Fatalf("re-edit request = %+v", reopened)
	}

	next, saveCmd := conflict.Update(runeKey('o'))
	overwriting := next.(Model)
	if overwriting.state != stateSaving || saveCmd == nil {
		t.Fatalf("overwrite launch: state=%v cmd=%v", overwriting.state, saveCmd != nil)
	}
	saveMsg, ok := saveCmd().(saveFinishedMsg)
	if !ok || saveMsg.err != nil {
		t.Fatalf("overwrite save result = %#v", saveMsg)
	}
	if updateCalls != 1 || savedContent != "TODO Write the note\nduration:: 45m" {
		t.Fatalf("overwrite calls=%d content=%q", updateCalls, savedContent)
	}
	if fetchCalls != 1 {
		t.Fatalf("overwrite re-ran stale fetch: fetchCalls=%d, want 1", fetchCalls)
	}
}

func TestUnchangedRemoteEditSavesWithoutConflict(t *testing.T) {
	updateCalls := 0
	client := &modelTestClient{update: func(context.Context, string, string) error {
		updateCalls++
		return nil
	}}
	data := testData()
	data.Tasks = []model.Task{{ID: "task-1", Text: "Write the note", Duration: 30 * time.Minute}}
	data.Sources = []run.Source{{Name: "", Client: client}}
	m := modelForTest(context.Background(), data, nil)
	m.ops.fetchBlock = func(_ context.Context, data Data, id string) (string, bool, error) {
		return data.Blocks[id].Content, true, nil
	}
	path := writeTempTask(t, "TODO Write the note\nduration:: 45m")
	next, cmd := m.Update(editorFinishedMsg{id: "task-1", path: path})
	if cmd == nil {
		t.Fatal("valid edit returned no save command")
	}
	msg, ok := cmd().(saveFinishedMsg)
	if !ok || msg.err != nil {
		t.Fatalf("save result = %#v", msg)
	}
	if updateCalls != 1 {
		t.Fatalf("updateCalls = %d, want 1", updateCalls)
	}
	if next.(Model).state != stateSaving {
		t.Fatalf("state = %v, want saving", next.(Model).state)
	}
}

func TestStaleTimeMapFixBlocksSave(t *testing.T) {
	updateCalls := 0
	client := &modelTestClient{update: func(context.Context, string, string) error {
		updateCalls++
		return nil
	}}
	data := testData()
	data.Tasks = []model.Task{{ID: "task-1", Text: "Write the note", Duration: 30 * time.Minute}}
	data.Sources = []run.Source{{Name: "", Client: client}}
	data.TimeMaps = []model.TimeMap{{Slug: "deep-work"}}
	m := modelForTest(context.Background(), data, nil)
	m.ops.fetchBlock = func(context.Context, Data, string) (string, bool, error) {
		return "TODO Write the note\nduration:: 60m", true, nil
	}
	m.state = stateInvalid
	m.selectedID = "task-1"
	m.editedContent = "TODO Write the note\nduration:: 30m\ntime-map:: nope"
	m.issues = []resolve.Issue{{Kind: resolve.IssueUnknownTimeMap, Detail: "nope"}}
	next, _ := m.Update(runeKey('t'))
	m = next.(Model)
	next, _ = m.Update(runeKey('j'))
	m = next.(Model)
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if cmd == nil || m.state != stateSaving {
		t.Fatalf("patched time-map did not enter saving: state=%v cmd=%v", m.state, cmd != nil)
	}
	msg := cmd()
	if _, ok := msg.(staleWriteMsg); !ok {
		t.Fatalf("time-map save returned %T, want staleWriteMsg", msg)
	}
	next, _ = m.Update(msg)
	conflict := next.(Model)
	if conflict.state != stateConflict || updateCalls != 0 {
		t.Fatalf("state=%v updateCalls=%d, want conflict with no write", conflict.state, updateCalls)
	}
}

func TestConflictReloadDiscardsDraft(t *testing.T) {
	initial := listTestData()
	updated := listTestData()
	updated.Tasks[0].Text = "Alpha reloaded"
	reloadCalls := 0
	m := modelForTest(context.Background(), initial, func(context.Context) (Data, error) {
		reloadCalls++
		return updated, nil
	})
	m.state = stateConflict
	m.selectedID = "t1"
	m.editedContent = "TODO draft"
	next, cmd := m.Update(runeKey('r'))
	loading := next.(Model)
	if loading.state != stateSaving || cmd == nil {
		t.Fatalf("conflict reload start: state=%v cmd=%v", loading.state, cmd != nil)
	}
	msg := cmd().(reloadedMsg)
	if msg.err != nil {
		t.Fatalf("reload error = %v", msg.err)
	}
	next, _ = loading.Update(msg)
	after := next.(Model)
	if after.state != stateList || reloadCalls != 1 || after.editedContent != "" {
		t.Fatalf("after conflict reload: state=%v reloads=%d draft=%q", after.state, reloadCalls, after.editedContent)
	}
	if after.data.Tasks[0].Text != "Alpha reloaded" {
		t.Fatalf("data not reloaded: %+v", after.data.Tasks[0])
	}
}

func TestNewTaskCreationIsNotBlockedByStaleGuard(t *testing.T) {
	client := &modelTestClient{appendBlock: func(context.Context, string, string) (*graph.Block, error) {
		return &graph.Block{UUID: "new-1"}, nil
	}}
	data := Data{
		Sources:      []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: client}},
		Inputs:       map[string]resolve.Input{"local": newItemTestInput("local", "Inbox", "Time Maps")},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	fetchCalls := 0
	m := modelForTest(context.Background(), data, nil)
	m.creating = true
	m.newSource = "local"
	m.newPage = "Inbox"
	m.editedContent = "TODO New task\nduration:: 30m"
	m.ops.fetchBlock = func(context.Context, Data, string) (string, bool, error) {
		fetchCalls++
		return "", false, errors.New("must not fetch for new task")
	}
	cmd, issues := m.prepareSave(m.editedContent)
	if cmd == nil || len(issues) != 0 {
		t.Fatalf("new task prepareSave = (%v, %+v)", cmd, issues)
	}
	msg, ok := cmd().(saveFinishedMsg)
	if !ok || msg.err != nil || msg.id != "new-1" {
		t.Fatalf("new task save result = %#v", msg)
	}
	if fetchCalls != 0 {
		t.Fatalf("stale fetch called %d times for new task", fetchCalls)
	}
}
