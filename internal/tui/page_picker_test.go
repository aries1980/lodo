package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/keep"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
	tasksqlite "github.com/aries1980/lodo/internal/sqlite"
)

func TestNewTaskPagePickerFiltersAndOffersCreateOnlyWhenNoMatch(t *testing.T) {
	m := pagePickerTestModel(t, &modelTestClient{}, "Inbox", "Projects", "Work")
	for _, r := range "PRO" {
		next, _ := m.Update(runeKey(r))
		m = next.(Model)
	}
	if got := m.picker.filtered(); len(got) != 1 || got[0].label != "Projects" {
		t.Fatalf("filtered pages = %#v", got)
	}
	view := m.View().Content
	if !strings.Contains(view, "Filter: PRO") || !strings.Contains(view, "(1 of 3)") || !strings.Contains(view, "> Projects") {
		t.Fatalf("filtered page picker view:\n%s", view)
	}
	if strings.Contains(view, "+ create page") {
		t.Fatalf("create row offered while matching existing page:\n%s", view)
	}
	next, _ := m.Update(tea.PasteMsg{Content: " Extra"})
	m = next.(Model)
	if m.picker.query != "PRO Extra" {
		t.Fatalf("query after paste = %q", m.picker.query)
	}
	if got := m.picker.filtered(); len(got) != 1 || !got[0].create || got[0].label != `+ create page "PRO Extra"` {
		t.Fatalf("create entry = %#v", got)
	}
	if view := m.View().Content; !strings.Contains(view, `+ create page "PRO Extra"`) {
		t.Fatalf("create row not rendered:\n%s", view)
	}
}

func TestNewTaskPagePickerFeedbackForTimeMapsAndExistingPages(t *testing.T) {
	m := pagePickerTestModel(t, &modelTestClient{}, "Inbox")
	for _, r := range "time maps" {
		next, _ := m.Update(runeKey(r))
		m = next.(Model)
	}
	view := m.View().Content
	if !strings.Contains(view, "cannot add tasks to the Time Maps page") {
		t.Fatalf("Time Maps rejection feedback missing:\n%s", view)
	}
	if strings.Contains(view, "+ create page") {
		t.Fatalf("create row shown for Time Maps:\n%s", view)
	}
	next, _ := m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m = next.(Model)
	next, _ = m.Update(tea.PasteMsg{Content: "  INBOX  "})
	m = next.(Model)
	view = m.View().Content
	if !strings.Contains(view, "Inbox exists — Enter to use it") {
		t.Fatalf("existing-page feedback missing:\n%s", view)
	}
	if strings.Contains(view, "+ create page") {
		t.Fatalf("create row shown for existing page:\n%s", view)
	}
	next, editorCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if editorCmd == nil || !m.creating || m.newPage != "Inbox" || m.newPageNew {
		t.Fatalf("existing match not selected: cmd=%v page=%q new=%v", editorCmd != nil, m.newPage, m.newPageNew)
	}
	m.pendingTmp = ""
}

func TestNewTaskPagePickerKeepNeverShowsCreateRow(t *testing.T) {
	data := Data{
		Sources: []run.Source{{Name: "keep", Backend: keep.BackendPersonal, Client: &modelTestClient{}}},
		Inputs: map[string]resolve.Input{
			"keep": newItemTestInput("keep", "Work", "Time Maps"),
		},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	if m.state != statePickPage || m.picker.creatable {
		t.Fatalf("keep picker state=%v creatable=%v", m.state, m.picker.creatable)
	}
	next, _ = m.Update(tea.PasteMsg{Content: "Brand New"})
	m = next.(Model)
	view := m.View().Content
	if strings.Contains(view, "+ create page") {
		t.Fatalf("keep backend offered create row:\n%s", view)
	}
	if !strings.Contains(view, "no matches") {
		t.Fatalf("keep no-match view:\n%s", view)
	}
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil || next.(Model).state != statePickPage {
		t.Fatalf("enter on empty keep list: state=%v cmd=%v", next.(Model).state, cmd != nil)
	}
}

func TestNewPageCreationWaitsForValidatedEditorSave(t *testing.T) {
	createCalls, appendCalls := 0, 0
	client := &modelTestClient{
		createPage: func(_ context.Context, name string) (*graph.Page, error) {
			createCalls++
			return &graph.Page{Name: name}, nil
		},
		appendBlock: func(_ context.Context, page, content string) (*graph.Block, error) {
			appendCalls++
			return &graph.Block{UUID: "new-validated"}, nil
		},
	}
	data := Data{
		Sources:      []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: client}},
		Inputs:       map[string]resolve.Input{"local": newItemTestInput("local", "Time Maps")},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	next, _ = m.Update(tea.PasteMsg{Content: "New List"})
	m = next.(Model)
	next, editorCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if editorCmd == nil || !m.creating || m.newPage != "New List" || !m.newPageNew {
		t.Fatalf("create page editor launch: cmd=%v creating=%v page=%q new=%v", editorCmd != nil, m.creating, m.newPage, m.newPageNew)
	}
	_ = m.pendingTmp
	m.pendingTmp = ""

	invalidPath := writeTempTask(t, "TODO Broken\nduration:: banana")
	next, saveCmd := m.Update(editorFinishedMsg{path: invalidPath, create: true})
	m = next.(Model)
	if saveCmd != nil || m.state != stateInvalid {
		t.Fatalf("invalid new page edit: state=%v cmd=%v", m.state, saveCmd != nil)
	}
	if createCalls != 0 || appendCalls != 0 {
		t.Fatalf("invalid edit wrote: create=%d append=%d", createCalls, appendCalls)
	}
	next, editorCmd = m.Update(runeKey('e'))
	m = next.(Model)
	if editorCmd == nil {
		t.Fatal("re-edit did not launch editor")
	}
	_ = m.pendingTmp
	m.pendingTmp = ""
	validPath := writeTempTask(t, "TODO Valid task\nduration:: 25m")
	next, saveCmd = m.Update(editorFinishedMsg{path: validPath, create: true})
	m = next.(Model)
	if saveCmd == nil {
		t.Fatalf("valid new page task blocked:\n%s", m.View().Content)
	}
	msg := saveCmd().(saveFinishedMsg)
	if msg.err != nil || msg.id != "new-validated" {
		t.Fatalf("save message = %+v", msg)
	}
	if createCalls != 1 || appendCalls != 1 {
		t.Fatalf("calls create=%d append=%d, want 1/1", createCalls, appendCalls)
	}
}
