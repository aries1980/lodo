package tui

import (
	"context"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/resolve"
)

func TestInjectedEditorCommandIsUsed(t *testing.T) {
	data := testData()
	data.Tasks = []model.Task{{ID: "task-1", Text: "Write the note", Duration: 30 * time.Minute}}
	var got editorRequest
	m := modelForTest(context.Background(), data, nil)
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		got = req
		return "", func() tea.Msg { return editorFinishedMsg{id: req.id} }
	}
	next, cmd := m.Update(runeKey('e'))
	if cmd == nil {
		t.Fatal("edit key returned no command")
	}
	if got.id != "task-1" || got.create || got.content != "TODO Write the note\nduration:: 30m" {
		t.Fatalf("editor request = %+v", got)
	}
	if next.(Model).pendingTmp != "" {
		t.Fatalf("pendingTmp = %q, want empty", next.(Model).pendingTmp)
	}
}

func TestInjectedSaveCommandIsUsedByPrepareSave(t *testing.T) {
	data := testData()
	sent := false
	m := modelForTest(context.Background(), data, nil)
	m.selectedID = "task-1"
	m.ops.fetchBlock = func(_ context.Context, data Data, id string) (string, bool, error) {
		return data.Blocks[id].Content, true, nil
	}
	m.ops.saveEdited = func(context.Context, Data, string, string) tea.Cmd {
		return func() tea.Msg {
			sent = true
			return saveFinishedMsg{id: "task-1"}
		}
	}
	cmd, issues := m.prepareSave("TODO Write the note\nduration:: 45m")
	if cmd == nil || len(issues) != 0 {
		t.Fatalf("prepareSave() = (%v, %+v), want save command", cmd, issues)
	}
	if msg, ok := cmd().(saveFinishedMsg); !ok || msg.id != "task-1" || !sent {
		t.Fatalf("save command result = %#v sent=%v", msg, sent)
	}
}

func TestSharedPickerStateUsedForTimeMapFix(t *testing.T) {
	data := testData()
	m := modelForTest(context.Background(), data, nil)
	m.state = stateInvalid
	m.creating = true
	m.newSource = ""
	m.newPage = "2026-01-01"
	m.editedContent = "TODO New task\nduration:: 30m\ntime-map:: nope"
	m.issues = []resolve.Issue{{Kind: resolve.IssueUnknownTimeMap, Detail: "nope"}}
	var saved string
	m.ops.saveNew = func(_ context.Context, _ Data, source, page string, create bool, content string) tea.Cmd {
		return func() tea.Msg {
			saved = source + "/" + page + ":" + content
			return saveFinishedMsg{id: "new-id", content: content}
		}
	}
	next, _ := m.Update(runeKey('t'))
	m = next.(Model)
	if m.state != stateFixMap || len(m.picker.options) == 0 || m.picker.options[0] != "(default — clear time-map::)" {
		t.Fatalf("time-map picker = state %v options %#v", m.state, m.picker.options)
	}
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if cmd == nil || m.state != stateSaving {
		t.Fatalf("default time-map fix did not save: state=%v cmd=%v", m.state, cmd != nil)
	}
	_ = cmd().(saveFinishedMsg)
	if saved != "/2026-01-01:TODO New task\nduration:: 30m" {
		t.Fatalf("saved = %q", saved)
	}
}

func TestSubmitDraftValidationAndSaveShareOnePath(t *testing.T) {
	data := testData()
	m := modelForTest(context.Background(), data, nil)
	m.selectedID = "task-1"
	m.ops.fetchBlock = func(_ context.Context, data Data, id string) (string, bool, error) {
		return data.Blocks[id].Content, true, nil
	}
	m.ops.saveEdited = func(context.Context, Data, string, string) tea.Cmd {
		return func() tea.Msg { return saveFinishedMsg{id: "task-1"} }
	}
	next, cmd := m.submitDraft("TODO Write the note\nduration:: banana")
	invalid := next.(Model)
	if cmd != nil || invalid.state != stateInvalid || len(invalid.issues) == 0 {
		t.Fatalf("invalid draft: state=%v cmd=%v issues=%+v", invalid.state, cmd != nil, invalid.issues)
	}
	next, cmd = m.submitDraft("TODO Write the note\nduration:: 45m")
	if cmd == nil || next.(Model).state != stateSaving {
		t.Fatalf("valid draft: state=%v cmd=%v", next.(Model).state, cmd != nil)
	}
}

func TestIncludesResolveIssuesForValidation(t *testing.T) {
	issues := ensureIssues([]resolve.Issue{{Kind: resolve.IssueUnknownTimeMap, Detail: "x"}}, "ctx", "fallback")
	if len(issues) != 1 || issues[0].Kind != resolve.IssueUnknownTimeMap {
		t.Fatalf("ensureIssues kept issues = %+v", issues)
	}
	issues = ensureIssues(nil, "ctx", "fallback")
	if len(issues) != 1 || issues[0].Detail != "fallback" {
		t.Fatalf("ensureIssues fallback = %+v", issues)
	}
}
