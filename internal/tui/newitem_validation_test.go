package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
	tasksqlite "github.com/aries1980/lodo/internal/sqlite"
)

func TestValidateNewRejectsEmptyTitle(t *testing.T) {
	for _, content := range []string{"TODO \nduration:: 30m", "TODO\nduration:: 30m", "TODO   \nduration:: 30m"} {
		d := testData()
		_, issues, ok := ValidateNew(&d, "", "2026-01-01", content)
		if ok || len(issues) == 0 {
			t.Fatalf("ValidateNew(%q) = ok=%v issues=%+v, want rejection", content, ok, issues)
		}
		found := false
		for _, is := range issues {
			if strings.Contains(is.Detail, "non-empty task title") {
				found = true
			}
		}
		if !found {
			t.Fatalf("empty-title issues = %+v, want clear detail", issues)
		}
	}
}

func TestValidateNewWarnsOnDuplicateTextOnlyOnTargetPage(t *testing.T) {
	input := newItemTestInput("local", "Inbox", "Other", "Time Maps")
	input.Trees["Inbox"] = []*graph.Block{{
		UUID:      "existing",
		Content:   "TODO Write report\nduration:: 30m",
		Marker:    "TODO",
		PropsText: map[string]any{"duration": "30m"},
	}}
	input.Trees["Other"] = []*graph.Block{{
		UUID:      "other",
		Content:   "TODO Different task\nduration:: 30m",
		Marker:    "TODO",
		PropsText: map[string]any{"duration": "30m"},
	}}
	data := Data{
		Sources:      []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: &modelTestClient{}}},
		Inputs:       map[string]resolve.Input{"local": input},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	task, issues, warnings, ok := ValidateNewWithWarnings(&data, "local", "Inbox", "TODO  write REPORT \nduration:: 45m")
	if !ok || len(issues) != 0 {
		t.Fatalf("duplicate validation should be non-blocking: ok=%v issues=%+v", ok, issues)
	}
	if task.Text != "write REPORT" {
		t.Fatalf("resolved task text = %q", task.Text)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "same text already exists") {
		t.Fatalf("warnings = %#v, want one duplicate warning", warnings)
	}
	_, _, warningsOther, ok := ValidateNewWithWarnings(&data, "local", "Other", "TODO Write report\nduration:: 45m")
	if !ok || len(warningsOther) != 0 {
		t.Fatalf("same text on other page should not warn: ok=%v warnings=%#v", ok, warningsOther)
	}
}

func TestNewTaskDuplicateRequiresExplicitConfirmation(t *testing.T) {
	appendCalls := 0
	client := &modelTestClient{appendBlock: func(_ context.Context, _, content string) (*graph.Block, error) {
		appendCalls++
		return &graph.Block{UUID: "new-duplicate"}, nil
	}}
	input := newItemTestInput("local", "Inbox", "Time Maps")
	input.Trees["Inbox"] = []*graph.Block{{
		UUID:      "existing",
		Content:   "TODO Write report\nduration:: 30m",
		Marker:    "TODO",
		PropsText: map[string]any{"duration": "30m"},
	}}
	data := Data{
		Sources:      []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: client}},
		Inputs:       map[string]resolve.Input{"local": input},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	path := writeTempTask(t, "TODO write REPORT\nduration:: 45m")
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		return path, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: path, create: req.create}
		}
	}
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	next, editorCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if editorCmd == nil {
		t.Fatal("new task editor not launched")
	}
	next, saveCmd := m.Update(editorCmd())
	duplicate := next.(Model)
	if saveCmd != nil || duplicate.state != stateDuplicateConfirm {
		t.Fatalf("duplicate draft state=%v cmd=%v, want duplicate-confirm without save", duplicate.state, saveCmd != nil)
	}
	if appendCalls != 0 {
		t.Fatalf("duplicate task saved without confirmation: appends=%d", appendCalls)
	}
	view := duplicate.View().Content
	for _, want := range []string{"Duplicate task text", "Warning:", "same text already exists", "New task -> local / Inbox", "y: save anyway", "esc: discard"} {
		if !strings.Contains(view, want) {
			t.Fatalf("duplicate view missing %q:\n%s", want, view)
		}
	}
	next, confirmCmd := duplicate.Update(runeKey('y'))
	confirmed := next.(Model)
	if confirmed.state != stateSaving || confirmCmd == nil {
		t.Fatalf("confirm save: state=%v cmd=%v", confirmed.state, confirmCmd != nil)
	}
	msg := confirmCmd().(saveFinishedMsg)
	if msg.err != nil || msg.id != "new-duplicate" || appendCalls != 1 {
		t.Fatalf("confirmed save = %+v appends=%d", msg, appendCalls)
	}
}

func TestNewTaskDestinationChangeFromInvalidScreenPreservesDraft(t *testing.T) {
	editorCalls := 0
	client := &modelTestClient{}
	input := newItemTestInput("local", "Inbox", "Projects", "Time Maps")
	data := Data{
		Sources:      []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: client}},
		Inputs:       map[string]resolve.Input{"local": input},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	path := writeTempTask(t, "TODO Draft task\nduration:: banana")
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		editorCalls++
		return path, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: path, create: req.create}
		}
	}
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	next, editorCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	next, saveCmd := m.Update(editorCmd())
	invalid := next.(Model)
	if saveCmd != nil || invalid.state != stateInvalid || !invalid.creating {
		t.Fatalf("invalid draft: state=%v cmd=%v creating=%v", invalid.state, saveCmd != nil, invalid.creating)
	}
	if view := invalid.View().Content; !strings.Contains(view, "New task -> local / Inbox") || !strings.Contains(view, "d: change destination") {
		t.Fatalf("invalid view missing breadcrumb/destination hint:\n%s", view)
	}
	next, _ = invalid.Update(runeKey('d'))
	choosing := next.(Model)
	if choosing.state != statePickPage || !choosing.changingDestination {
		t.Fatalf("destination change start: state=%v changing=%v", choosing.state, choosing.changingDestination)
	}
	if choosing.picker.values[choosing.picker.cursor] != "Inbox" {
		t.Fatalf("page picker cursor = %q, want Inbox", choosing.picker.values[choosing.picker.cursor])
	}
	next, _ = choosing.Update(runeKey('j'))
	choosing = next.(Model)
	if choosing.picker.values[choosing.picker.cursor] != "Projects" {
		t.Fatalf("page picker cursor after j = %q, want Projects", choosing.picker.values[choosing.picker.cursor])
	}
	next, cmd := choosing.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	revalidated := next.(Model)
	if cmd != nil || revalidated.state != stateInvalid {
		t.Fatalf("revalidation: state=%v cmd=%v\n%s", revalidated.state, cmd != nil, revalidated.View().Content)
	}
	if revalidated.newPage != "Projects" || revalidated.newSource != "local" {
		t.Fatalf("destination = %q/%q, want local/Projects", revalidated.newSource, revalidated.newPage)
	}
	if revalidated.editedContent != "TODO Draft task\nduration:: banana" || !strings.Contains(revalidated.View().Content, "Draft task") {
		t.Fatalf("draft not preserved: %q", revalidated.editedContent)
	}
	if !strings.Contains(revalidated.View().Content, "New task -> local / Projects") {
		t.Fatalf("breadcrumb did not update:\n%s", revalidated.View().Content)
	}
	if editorCalls != 1 {
		t.Fatalf("destination change reopened editor: calls=%d", editorCalls)
	}
}

func TestNewTaskDestinationChangeRevalidatesAgainstNewSource(t *testing.T) {
	var savedSource, savedPage, savedContent string
	client := &modelTestClient{}
	localInput := newItemTestInput("local", "Inbox", "Time Maps")
	localInput.Trees["Time Maps"] = []*graph.Block{{
		UUID:       "map-1",
		Content:    "Deep Work",
		Properties: map[string]any{"default": true},
		Children:   []*graph.Block{{UUID: "w-1", Content: "Mon-Fri 09:00-12:00"}},
	}}
	workInput := newItemTestInput("work", "Work")
	data := Data{
		Sources: []run.Source{
			{Name: "local", Backend: tasksqlite.Backend, Client: client},
			{Name: "work", Backend: tasksqlite.Backend, Client: client},
		},
		Inputs: map[string]resolve.Input{
			"local": localInput,
			"work":  workInput,
		},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	path := writeTempTask(t, "TODO Draft task\nduration:: 30m\ntime-map:: deep-work")
	editorCalls := 0
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		editorCalls++
		return path, nil
	}
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	next, _ = m.Update(runeKey('j'))
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	next, cmd := m.Update(editorFinishedMsg{path: path, create: true})
	m = next.(Model)
	if cmd != nil || m.state != stateInvalid || m.newSource != "work" {
		t.Fatalf("work draft should be invalid due local-only time-map: state=%v source=%q\n%s", m.state, m.newSource, m.View().Content)
	}
	if !strings.Contains(m.View().Content, "unknown-time-map") {
		t.Fatalf("expected unknown-time-map on work:\n%s", m.View().Content)
	}
	m.ops.saveNew = func(_ context.Context, _ Data, source, page string, create bool, content string) tea.Cmd {
		savedSource, savedPage, savedContent = source, page, content
		return func() tea.Msg {
			return saveFinishedMsg{id: "new-local", content: content}
		}
	}
	next, _ = m.Update(runeKey('d'))
	m = next.(Model)
	if m.state != statePickSource {
		t.Fatalf("state after d = %v, want source picker", m.state)
	}
	next, _ = m.Update(runeKey('k'))
	m = next.(Model)
	if m.picker.values[m.picker.cursor] != "local" {
		t.Fatalf("source picker cursor = %q, want local", m.picker.values[m.picker.cursor])
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.state != statePickPage {
		t.Fatalf("state after source pick = %v, want page picker", m.state)
	}
	next, saveCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if saveCmd == nil || m.state != stateSaving {
		t.Fatalf("moved draft did not revalidate/save: state=%v cmd=%v\n%s", m.state, saveCmd != nil, m.View().Content)
	}
	if savedSource != "local" || savedPage != "Inbox" || !strings.Contains(savedContent, "time-map:: deep-work") {
		t.Fatalf("save target = %q/%q content=%q", savedSource, savedPage, savedContent)
	}
	if editorCalls != 1 {
		t.Fatalf("destination change reopened editor: calls=%d", editorCalls)
	}
	msg := saveCmd().(saveFinishedMsg)
	if msg.err != nil || msg.id != "new-local" {
		t.Fatalf("save message = %+v", msg)
	}
}

func TestNewPagePartialFailureMessageAndRetryIdempotence(t *testing.T) {
	createCalls, pageCalls, appendCalls := 0, 0, 0
	client := &modelTestClient{
		createPage: func(_ context.Context, name string) (*graph.Page, error) {
			createCalls++
			if createCalls == 1 {
				return &graph.Page{Name: name}, nil
			}
			return nil, errors.New("page already exists")
		},
		page: func(_ context.Context, _, name string) (*graph.Page, error) {
			pageCalls++
			return &graph.Page{Name: name}, nil
		},
		appendBlock: func(_ context.Context, _, _ string) (*graph.Block, error) {
			appendCalls++
			if appendCalls == 1 {
				return nil, errors.New("disk full")
			}
			return &graph.Block{UUID: "new-partial"}, nil
		},
	}
	input := newItemTestInput("local", "Inbox", "Time Maps")
	data := Data{
		Sources:      []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: client}},
		Inputs:       map[string]resolve.Input{"local": input},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	m.creating = true
	m.newSource = "local"
	m.newPage = "New List"
	m.newPageNew = true
	m.editedContent = "TODO New task\nduration:: 30m"
	next, saveCmd := m.submitDraft(m.editedContent)
	m = next.(Model)
	if saveCmd == nil {
		t.Fatalf("valid new task did not save:\n%s", m.View().Content)
	}
	msg := saveCmd().(saveFinishedMsg)
	if msg.err == nil || !msg.pageCreated {
		t.Fatalf("partial failure message = %+v, want pageCreated error", msg)
	}
	if !strings.Contains(msg.err.Error(), `page "New List" was created`) {
		t.Fatalf("error = %q, want explicit page-created message", msg.err.Error())
	}
	next, _ = m.Update(msg)
	failed := next.(Model)
	if failed.state != stateSaveFailed {
		t.Fatalf("state after partial failure = %v, want save-failed", failed.state)
	}
	view := failed.View().Content
	if !strings.Contains(view, `page "New List" was created`) || !strings.Contains(view, "retry save") {
		t.Fatalf("partial failure not explicit or not retryable:\n%s", view)
	}
	next, retryCmd := failed.Update(runeKey('s'))
	updated := next.(Model)
	if retryCmd == nil || updated.state != stateSaving {
		t.Fatalf("retry launch: state=%v cmd=%v", updated.state, retryCmd != nil)
	}
	retryMsg := retryCmd().(saveFinishedMsg)
	if retryMsg.err != nil || retryMsg.id != "new-partial" {
		t.Fatalf("retry result = %+v", retryMsg)
	}
	if createCalls != 2 || pageCalls != 1 || appendCalls != 2 {
		t.Fatalf("calls create=%d page=%d append=%d, want 2/1/2", createCalls, pageCalls, appendCalls)
	}
}
