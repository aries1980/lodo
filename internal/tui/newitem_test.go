package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/keep"
	"github.com/aries1980/lodo/internal/logseq"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
	tasksqlite "github.com/aries1980/lodo/internal/sqlite"
)

func runeKey(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

func newItemTestInput(graphName string, pages ...string) resolve.Input {
	in := resolve.Input{
		Graph:        graphName,
		Trees:        map[string][]*graph.Block{},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	for _, name := range pages {
		in.Pages = append(in.Pages, &graph.Page{Name: name})
		in.Trees[name] = nil
	}
	return in
}

func writeTempTask(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "task.md")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func newPageNameTestModel(t *testing.T, client *modelTestClient, pages ...string) Model {
	t.Helper()
	allPages := append(append([]string(nil), pages...), "Time Maps")
	data := Data{
		Sources: []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: client}},
		Inputs: map[string]resolve.Input{
			"local": newItemTestInput("local", allPages...),
		},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	if m.state != statePickPage {
		t.Fatalf("state after n = %v, want pick-page", m.state)
	}
	for m.picker.values[m.picker.cursor] != newPageMarker {
		if m.picker.cursor >= len(m.picker.values)-1 {
			t.Fatalf("new page option not found in %#v", m.picker.values)
		}
		next, _ = m.Update(runeKey('j'))
		m = next.(Model)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.state != stateNewPageName {
		t.Fatalf("state after new page pick = %v, want new-page-name", m.state)
	}
	return m
}

func TestNewItemExistingPaddedPageAppendsCanonicalName(t *testing.T) {
	var appendedPage string
	client := &modelTestClient{appendBlock: func(_ context.Context, page, content string) (*graph.Block, error) {
		appendedPage = page
		return &graph.Block{UUID: "new-padded"}, nil
	}}
	data := Data{
		Sources: []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: client}},
		Inputs: map[string]resolve.Input{
			"local": newItemTestInput("local", "  Work  ", "Time Maps"),
		},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	if m.state != statePickPage || len(m.picker.values) < 1 || m.picker.values[0] != "  Work  " {
		t.Fatalf("state after n = %v values=%#v", m.state, m.picker.values)
	}
	next, editorCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if editorCmd == nil || m.newPage != "  Work  " || m.newPageNew {
		t.Fatalf("after padded page pick: cmd=%v page=%q new=%v", editorCmd != nil, m.newPage, m.newPageNew)
	}
	_ = os.Remove(m.pendingTmp)
	m.pendingTmp = ""

	path := writeTempTask(t, "TODO Padded task\nduration:: 20m")
	next, saveCmd := m.Update(editorFinishedMsg{path: path, create: true})
	m = next.(Model)
	if saveCmd == nil {
		t.Fatalf("padded existing page blocked:\n%s", m.View().Content)
	}
	saveMsg := saveCmd().(saveFinishedMsg)
	if saveMsg.err != nil || saveMsg.id != "new-padded" {
		t.Fatalf("save message = %+v", saveMsg)
	}
	if appendedPage != "  Work  " {
		t.Fatalf("appended page = %q, want canonical %q", appendedPage, "  Work  ")
	}
}

func TestNewPageNamePasteSubmitsTrimmedPage(t *testing.T) {
	var createdPage, appendedPage string
	client := &modelTestClient{
		createPage: func(_ context.Context, name string) (*graph.Page, error) {
			createdPage = name
			return &graph.Page{Name: name}, nil
		},
		appendBlock: func(_ context.Context, page, content string) (*graph.Block, error) {
			appendedPage = page
			return &graph.Block{UUID: "new-paste"}, nil
		},
	}
	m := newPageNameTestModel(t, client)
	if !m.pageField.Focused() {
		t.Fatal("page name input not focused on entry")
	}
	next, _ := m.Update(tea.PasteMsg{Content: "  Pasted List  "})
	m = next.(Model)
	if got := m.pageField.Value(); got != "  Pasted List  " {
		t.Fatalf("page input after paste = %q", got)
	}
	if view := m.View().Content; !strings.Contains(view, "Pasted") {
		t.Fatalf("pasted page name not visible:\n%s", view)
	}
	next, editorCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if editorCmd == nil || m.state != stateList || !m.creating || m.newPage != "Pasted List" || !m.newPageNew {
		t.Fatalf("after pasted page submit: state=%v creating=%v page=%q new=%v cmd=%v", m.state, m.creating, m.newPage, m.newPageNew, editorCmd != nil)
	}
	if m.pageField.Value() != "" || m.pageField.Focused() {
		t.Fatalf("page input not cleared after submit: value=%q focused=%v", m.pageField.Value(), m.pageField.Focused())
	}
	_ = os.Remove(m.pendingTmp)
	m.pendingTmp = ""

	path := writeTempTask(t, "TODO Pasted task\nduration:: 10m")
	next, saveCmd := m.Update(editorFinishedMsg{path: path, create: true})
	m = next.(Model)
	if saveCmd == nil {
		t.Fatalf("pasted new page blocked:\n%s", m.View().Content)
	}
	saveMsg := saveCmd().(saveFinishedMsg)
	if saveMsg.err != nil || saveMsg.id != "new-paste" {
		t.Fatalf("save message = %+v", saveMsg)
	}
	if createdPage != "Pasted List" || appendedPage != "Pasted List" {
		t.Fatalf("created=%q appended=%q", createdPage, appendedPage)
	}
}

func TestNewPageNameEditingKeysAndEscape(t *testing.T) {
	m := newPageNameTestModel(t, &modelTestClient{})
	for _, r := range "Inbox" {
		next, _ := m.Update(runeKey(r))
		m = next.(Model)
	}
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	m = next.(Model)
	if got := m.pageField.Value(); got != "Inbo" {
		t.Fatalf("after backspace = %q, want Inbo", got)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDelete})
	m = next.(Model)
	if got := m.pageField.Value(); got != "Inb" {
		t.Fatalf("after left/delete = %q, want Inb", got)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyHome})
	m = next.(Model)
	next, _ = m.Update(runeKey('X'))
	m = next.(Model)
	if got := m.pageField.Value(); got != "XInb" {
		t.Fatalf("after home/insert = %q, want XInb", got)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m = next.(Model)
	if got := m.pageField.Value(); got != "" {
		t.Fatalf("after ctrl+u = %q, want empty", got)
	}
	next, _ = m.Update(tea.PasteMsg{Content: "Scratch"})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	if m.state != statePickPage || m.pageField.Value() != "" || m.pageField.Focused() {
		t.Fatalf("after esc: state=%v value=%q focused=%v", m.state, m.pageField.Value(), m.pageField.Focused())
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.state != stateNewPageName || !m.pageField.Focused() || m.pageField.Value() != "" {
		t.Fatalf("re-entry: state=%v value=%q focused=%v", m.state, m.pageField.Value(), m.pageField.Focused())
	}
}

func TestNewPageNameRejectsCaseInsensitiveDuplicateAndTrims(t *testing.T) {
	m := newPageNameTestModel(t, &modelTestClient{}, "Inbox")
	next, _ := m.Update(tea.PasteMsg{Content: "  inbox  "})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.state != stateNewPageName || !strings.Contains(m.View().Content, "already exists") {
		t.Fatalf("duplicate page not rejected:\n%s", m.View().Content)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m = next.(Model)
	next, _ = m.Update(tea.PasteMsg{Content: "  Projects  "})
	m = next.(Model)
	next, editorCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if editorCmd == nil || m.state != stateList || m.newPage != "Projects" || !m.newPageNew {
		t.Fatalf("trimmed new page: state=%v page=%q new=%v cmd=%v", m.state, m.newPage, m.newPageNew, editorCmd != nil)
	}
	_ = os.Remove(m.pendingTmp)
	m.pendingTmp = ""
}

func TestNewItemFlowSelectsBackendAndSaves(t *testing.T) {
	var localCalls, workCalls []string
	local := &modelTestClient{appendBlock: func(_ context.Context, page, content string) (*graph.Block, error) {
		localCalls = append(localCalls, page+":"+content)
		return &graph.Block{UUID: "local-1"}, nil
	}}
	work := &modelTestClient{appendBlock: func(_ context.Context, page, content string) (*graph.Block, error) {
		workCalls = append(workCalls, page+":"+content)
		return &graph.Block{UUID: "new-1"}, nil
	}}
	reloadData := Data{
		Sources: []run.Source{
			{Name: "local", Backend: tasksqlite.Backend, Client: local},
			{Name: "work", Backend: tasksqlite.Backend, Client: work},
		},
		Tasks: []model.Task{{
			ID:       "new-1",
			Text:     "New task",
			Graph:    "work",
			Duration: 45 * time.Minute,
		}},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), Data{
		Sources: reloadData.Sources,
		Inputs: map[string]resolve.Input{
			"local": newItemTestInput("local", "Inbox", "Time Maps"),
			"work":  newItemTestInput("work", "Work"),
		},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}, func(context.Context) (Data, error) { return reloadData, nil })

	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	if m.state != statePickSource {
		t.Fatalf("state after n = %v, want pick-source", m.state)
	}
	if view := m.View().Content; !strings.Contains(view, "Select task backend") || !strings.Contains(view, "local") || !strings.Contains(view, "work") {
		t.Fatalf("source picker view:\n%s", view)
	}

	next, _ = m.Update(runeKey('j'))
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.state != statePickPage || m.newSource != "work" {
		t.Fatalf("state/source after source pick = (%v, %q), want pick-page work", m.state, m.newSource)
	}
	if len(m.picker.values) != 2 || m.picker.values[0] != "Work" || m.picker.values[1] != newPageMarker {
		t.Fatalf("page picker values = %#v", m.picker.values)
	}

	next, editorTeaCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if editorTeaCmd == nil || !m.creating || m.newPage != "Work" || m.newPageNew {
		t.Fatalf("after page pick: creating=%v page=%q new=%v cmd=%v", m.creating, m.newPage, m.newPageNew, editorTeaCmd != nil)
	}
	if template, err := os.ReadFile(m.pendingTmp); err != nil || !strings.Contains(string(template), "TODO") {
		t.Fatalf("new item template = %q, err = %v", template, err)
	}
	_ = os.Remove(m.pendingTmp)
	m.pendingTmp = ""

	path := writeTempTask(t, "TODO New task\nduration:: 45m\n  # lodo-tui: hidden hint")
	next, saveTeaCmd := m.Update(editorFinishedMsg{path: path, create: true})
	m = next.(Model)
	if saveTeaCmd == nil || m.state != stateSaving {
		t.Fatalf("after valid new item editor: state=%v cmd=%v", m.state, saveTeaCmd != nil)
	}
	saveMsg, ok := saveTeaCmd().(saveFinishedMsg)
	if !ok {
		t.Fatalf("save command returned %T, want saveFinishedMsg", saveTeaCmd())
	}
	if saveMsg.err != nil || saveMsg.id != "new-1" {
		t.Fatalf("save message = %+v", saveMsg)
	}
	wantContent := "TODO New task\nduration:: 45m"
	if len(workCalls) != 1 || workCalls[0] != "Work:"+wantContent {
		t.Fatalf("work calls = %#v, want one append to Work", workCalls)
	}
	if len(localCalls) != 0 {
		t.Fatalf("local calls = %#v, want none", localCalls)
	}

	next, reloadTeaCmd := m.Update(saveMsg)
	m = next.(Model)
	if reloadTeaCmd == nil {
		t.Fatal("successful new item returned no reload command")
	}
	next, _ = m.Update(reloadTeaCmd())
	m = next.(Model)
	if m.state != stateList || m.creating || m.newSource != "" || m.newPage != "" || m.selectedID != "new-1" {
		t.Fatalf("after reload: state=%v creating=%v source=%q page=%q selected=%q", m.state, m.creating, m.newSource, m.newPage, m.selectedID)
	}
}

func TestNewItemFlowCreatesNewPage(t *testing.T) {
	var order []string
	var createdPage, appendedPage, appendedContent string
	client := &modelTestClient{
		createPage: func(_ context.Context, name string) (*graph.Page, error) {
			order = append(order, "create")
			createdPage = name
			return &graph.Page{Name: name}, nil
		},
		appendBlock: func(_ context.Context, page, content string) (*graph.Block, error) {
			order = append(order, "append")
			appendedPage = page
			appendedContent = content
			return &graph.Block{UUID: "new-2"}, nil
		},
	}
	data := Data{
		Sources: []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: client}},
		Inputs: map[string]resolve.Input{
			"local": newItemTestInput("local", "Time Maps"),
		},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)

	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	if m.state != statePickPage || len(m.picker.values) != 1 || m.picker.values[0] != newPageMarker {
		t.Fatalf("state after n = %v values=%#v", m.state, m.picker.values)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.state != stateNewPageName {
		t.Fatalf("state after new page pick = %v", m.state)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.state != stateNewPageName || !strings.Contains(m.View().Content, "page name is required") {
		t.Fatalf("empty page name not rejected:\n%s", m.View().Content)
	}
	for _, r := range "Inbox" {
		next, _ = m.Update(runeKey(r))
		m = next.(Model)
	}
	next, editorTeaCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if editorTeaCmd == nil || m.state != stateList || !m.creating || m.newPage != "Inbox" || !m.newPageNew {
		t.Fatalf("after new page name: state=%v creating=%v page=%q new=%v", m.state, m.creating, m.newPage, m.newPageNew)
	}
	_ = os.Remove(m.pendingTmp)
	m.pendingTmp = ""

	path := writeTempTask(t, "TODO New page task\nduration:: 1h")
	next, saveTeaCmd := m.Update(editorFinishedMsg{path: path, create: true})
	m = next.(Model)
	if saveTeaCmd == nil {
		t.Fatalf("valid new page task blocked:\n%s", m.View().Content)
	}
	saveMsg := saveTeaCmd().(saveFinishedMsg)
	if saveMsg.err != nil || saveMsg.id != "new-2" {
		t.Fatalf("save message = %+v", saveMsg)
	}
	if strings.Join(order, ",") != "create,append" {
		t.Fatalf("call order = %v, want create then append", order)
	}
	if createdPage != "Inbox" || appendedPage != "Inbox" || appendedContent != "TODO New page task\nduration:: 1h" {
		t.Fatalf("created=%q appended=%q content=%q", createdPage, appendedPage, appendedContent)
	}
}

func TestNewItemSaveToleratesExistingPageAfterCreateError(t *testing.T) {
	appended := false
	client := &modelTestClient{
		createPage: func(context.Context, string) (*graph.Page, error) {
			return nil, errors.New("page already exists")
		},
		page: func(_ context.Context, _, name string) (*graph.Page, error) {
			return &graph.Page{Name: name}, nil
		},
		appendBlock: func(_ context.Context, _, _ string) (*graph.Block, error) {
			appended = true
			return &graph.Block{UUID: "new-3"}, nil
		},
	}
	data := Data{Sources: []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: client}}}
	msg := newItemSaveCmd(context.Background(), data, "local", "Inbox", true, "TODO Retry\nduration:: 30m")().(saveFinishedMsg)
	if msg.err != nil || msg.id != "new-3" || !appended {
		t.Fatalf("save message = %+v appended=%v", msg, appended)
	}
}

func TestNewItemValidationFailureBlocksSaveAndDiscardResets(t *testing.T) {
	appendCalls := 0
	client := &modelTestClient{appendBlock: func(context.Context, string, string) (*graph.Block, error) {
		appendCalls++
		return &graph.Block{UUID: "never"}, nil
	}}
	data := Data{
		Sources: []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: client}},
		Inputs: map[string]resolve.Input{
			"local": newItemTestInput("local", "Inbox", "Time Maps"),
		},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	_ = os.Remove(m.pendingTmp)
	m.pendingTmp = ""

	path := writeTempTask(t, "TODO Broken\nduration:: banana")
	next, cmd := m.Update(editorFinishedMsg{path: path, create: true})
	m = next.(Model)
	if cmd != nil || m.state != stateInvalid || !m.creating {
		t.Fatalf("invalid new item: state=%v cmd=%v creating=%v", m.state, cmd != nil, m.creating)
	}
	if !strings.Contains(m.View().Content, "bad-property-value") {
		t.Fatalf("validation issue not visible:\n%s", m.View().Content)
	}
	if appendCalls != 0 {
		t.Fatalf("append calls = %d, want none", appendCalls)
	}

	next, cmd = m.Update(runeKey('e'))
	m = next.(Model)
	if cmd == nil || m.pendingTmp == "" {
		t.Fatal("re-edit did not open a new-item editor")
	}
	_ = os.Remove(m.pendingTmp)
	m.pendingTmp = ""

	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	if m.state != stateList || m.creating || m.newSource != "" || m.newPage != "" || m.issues != nil {
		t.Fatalf("after discard: state=%v creating=%v source=%q page=%q issues=%v", m.state, m.creating, m.newSource, m.newPage, m.issues)
	}
	if appendCalls != 0 {
		t.Fatalf("append calls after discard = %d, want none", appendCalls)
	}
}

func TestNewItemTimeMapFixSaves(t *testing.T) {
	var gotContent string
	client := &modelTestClient{appendBlock: func(_ context.Context, _, content string) (*graph.Block, error) {
		gotContent = content
		return &graph.Block{UUID: "new-4"}, nil
	}}
	input := newItemTestInput("local", "Inbox", "Time Maps")
	input.Trees["Time Maps"] = []*graph.Block{{
		UUID:       "map-1",
		Content:    "Deep Work",
		Properties: map[string]any{"default": true},
		Children:   []*graph.Block{{UUID: "w-1", Content: "Mon-Fri 09:00-12:00"}},
	}}
	data := Data{
		Sources: []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: client}},
		Inputs: map[string]resolve.Input{
			"local": input,
		},
		TimeMaps:     []model.TimeMap{{Slug: "deep-work"}},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	_ = os.Remove(m.pendingTmp)
	m.pendingTmp = ""

	path := writeTempTask(t, "TODO New task\nduration:: 30m\ntime-map:: nope")
	next, _ = m.Update(editorFinishedMsg{path: path, create: true})
	m = next.(Model)
	if m.state != stateInvalid || !strings.Contains(m.View().Content, "unknown-time-map") {
		t.Fatalf("unknown time-map not blocked:\n%s", m.View().Content)
	}
	next, _ = m.Update(runeKey('t'))
	m = next.(Model)
	if m.state != stateFixMap {
		t.Fatalf("state after t = %v, want fix-map", m.state)
	}
	next, _ = m.Update(runeKey('j'))
	m = next.(Model)
	next, saveTeaCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if saveTeaCmd == nil || m.state != stateSaving {
		t.Fatalf("patched new item did not save: state=%v cmd=%v\n%s", m.state, saveTeaCmd != nil, m.View().Content)
	}
	msg := saveTeaCmd().(saveFinishedMsg)
	if msg.err != nil {
		t.Fatalf("save error = %v", msg.err)
	}
	if !strings.Contains(gotContent, "time-map:: deep-work") || strings.Contains(gotContent, "nope") {
		t.Fatalf("saved content = %q", gotContent)
	}
}

func TestNewItemKeepHasNoNewPageOption(t *testing.T) {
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
	if m.state != statePickPage || len(m.picker.values) != 1 || m.picker.values[0] != "Work" {
		t.Fatalf("keep picker state=%v values=%#v, want only existing Work", m.state, m.picker.values)
	}

	empty := Data{
		Sources:      data.Sources,
		Inputs:       map[string]resolve.Input{"keep": newItemTestInput("keep", "Time Maps")},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	next, _ = modelForTest(context.Background(), empty, nil).Update(runeKey('n'))
	got := next.(Model)
	if got.state != stateList || !strings.Contains(got.status, "no task lists in keep") {
		t.Fatalf("state=%v status=%q, want list with no-task-lists status", got.state, got.status)
	}
}

func TestPickViewClipsLongListToTerminalHeightAndFollowsCursor(t *testing.T) {
	pages := make([]string, 0, 50)
	for i := 0; i < 50; i++ {
		pages = append(pages, fmt.Sprintf("Page %02d", i))
	}
	input := newItemTestInput("local", append(pages, "Time Maps")...)
	data := Data{
		Sources:      []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: &modelTestClient{}}},
		Inputs:       map[string]resolve.Input{"local": input},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 8})
	m = next.(Model)
	next, _ = m.Update(runeKey('n'))
	m = next.(Model)
	if m.state != statePickPage {
		t.Fatalf("state after n = %v, want pick-page", m.state)
	}

	checkView := func(t *testing.T, m Model) string {
		t.Helper()
		view := m.View().Content
		if got := len(strings.Split(view, "\n")); got > m.height {
			t.Fatalf("pick view has %d lines, terminal height %d:\n%s", got, m.height, view)
		}
		if m.picker.cursor < 0 || m.picker.cursor >= len(m.picker.options) {
			t.Fatalf("pick cursor %d out of range for %d options", m.picker.cursor, len(m.picker.options))
		}
		selected := m.picker.options[m.picker.cursor]
		if !strings.Contains(view, "> "+selected) {
			t.Fatalf("selected option %q not visible at cursor %d:\n%s", selected, m.picker.cursor, view)
		}
		return view
	}

	view := checkView(t, m)
	if !strings.Contains(view, "> Page 00") {
		t.Fatalf("first option not selected at start:\n%s", view)
	}
	if strings.Contains(view, "Page 49") {
		t.Fatalf("off-window option rendered at start:\n%s", view)
	}

	for i := 0; i < 10; i++ {
		next, _ = m.Update(runeKey('j'))
		m = next.(Model)
	}
	view = checkView(t, m)
	if m.picker.cursor != 10 {
		t.Fatalf("pick cursor = %d, want 10", m.picker.cursor)
	}
	if !strings.Contains(view, "↑") || !strings.Contains(view, "↓") {
		t.Fatalf("scroll indicators missing in middle of list:\n%s", view)
	}

	for m.picker.cursor < len(m.picker.options)-1 {
		next, _ = m.Update(runeKey('j'))
		m = next.(Model)
		_ = checkView(t, m)
	}
	view = checkView(t, m)
	if m.picker.values[m.picker.cursor] != newPageMarker || !strings.Contains(view, "> + new page…") {
		t.Fatalf("last option not selected/rendered:\n%s", view)
	}

	for m.picker.cursor > 0 {
		next, _ = m.Update(runeKey('k'))
		m = next.(Model)
		_ = checkView(t, m)
	}
	view = checkView(t, m)
	if !strings.Contains(view, "> Page 00") {
		t.Fatalf("first option not selected after scrolling back up:\n%s", view)
	}
}

func TestPickViewRendersShortListUnchanged(t *testing.T) {
	data := Data{
		Sources: []run.Source{{Name: "keep", Backend: keep.BackendPersonal, Client: &modelTestClient{}}},
		Inputs: map[string]resolve.Input{
			"keep": newItemTestInput("keep", "Work", "Home", "Time Maps"),
		},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 8})
	m = next.(Model)
	next, _ = m.Update(runeKey('n'))
	m = next.(Model)
	if m.state != statePickPage {
		t.Fatalf("state after n = %v, want pick-page", m.state)
	}
	view := m.View().Content
	if strings.Contains(view, "more") || strings.Contains(view, "↑") || strings.Contains(view, "↓") {
		t.Fatalf("short list should not show scroll indicators:\n%s", view)
	}
	for _, want := range []string{"Select task list", "> Work", "  Home", "enter: select"} {
		if !strings.Contains(view, want) {
			t.Fatalf("short list view missing %q:\n%s", want, view)
		}
	}
	if got := len(strings.Split(view, "\n")); got != 4 {
		t.Fatalf("short list pick view has %d lines, want 4:\n%s", got, view)
	}
}

func TestNewItemSaveToSQLitePersists(t *testing.T) {
	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "tasks.db")
	client, err := tasksqlite.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	if _, err := client.CreatePage(ctx, "Inbox"); err != nil {
		t.Fatal(err)
	}
	source := run.Source{Name: "local", Client: client, Backend: tasksqlite.Backend}
	_, input, _, _, err := run.LoadGraph(ctx, source, "Time Maps", time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	data := Data{
		Sources:      []run.Source{source},
		Inputs:       map[string]resolve.Input{"local": input},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	content := "TODO SQLite new task\nduration:: 20m"
	if _, issues, ok := ValidateNew(&data, "local", "Inbox", content); !ok {
		t.Fatalf("sqlite new task validation failed: %+v", issues)
	}
	msg := newItemSaveCmd(ctx, data, "local", "Inbox", false, content)().(saveFinishedMsg)
	if msg.err != nil || msg.id == "" {
		t.Fatalf("sqlite save message = %+v", msg)
	}
	res, _, _, _, err := run.LoadGraph(ctx, source, "Time Maps", time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, task := range res.Tasks {
		if task.ID == msg.id && task.Text == "SQLite new task" && task.Duration == 20*time.Minute {
			found = true
		}
	}
	if !found {
		t.Fatalf("saved sqlite task %q not found in %+v", msg.id, res.Tasks)
	}

	newPageContent := "TODO New list task\nduration:: 15m"
	if _, issues, ok := ValidateNew(&data, "local", "Projects", newPageContent); !ok {
		t.Fatalf("sqlite new page validation failed: %+v", issues)
	}
	pageMsg := newItemSaveCmd(ctx, data, "local", "Projects", true, newPageContent)().(saveFinishedMsg)
	if pageMsg.err != nil || pageMsg.id == "" {
		t.Fatalf("sqlite new page save message = %+v", pageMsg)
	}
	res, _, _, _, err = run.LoadGraph(ctx, source, "Time Maps", time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	found = false
	for _, task := range res.Tasks {
		if task.ID == pageMsg.id && task.Text == "New list task" && task.Duration == 15*time.Minute {
			found = true
		}
	}
	if !found {
		t.Fatalf("saved sqlite new-page task %q not found in %+v", pageMsg.id, res.Tasks)
	}
}

func TestBackendCapabilitiesAreExplicit(t *testing.T) {
	tests := []struct {
		name        string
		backend     string
		createPage  bool
		appendBlock bool
	}{
		{name: "logseq file", backend: logseq.BackendFile, createPage: true, appendBlock: true},
		{name: "logseq db", backend: logseq.BackendDB, createPage: true, appendBlock: true},
		{name: "sqlite", backend: tasksqlite.Backend, createPage: true, appendBlock: true},
		{name: "keep personal", backend: keep.BackendPersonal, appendBlock: true},
		{name: "keep workspace", backend: keep.BackendWorkspace},
		{name: "unknown", backend: "future-backend"},
		{name: "empty", backend: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := run.Source{Backend: tt.backend}
			caps := capabilitiesFor(source)
			if caps.createPage != tt.createPage || caps.appendBlock != tt.appendBlock {
				t.Fatalf("capabilitiesFor(%q) = %+v, want createPage=%v appendBlock=%v", tt.backend, caps, tt.createPage, tt.appendBlock)
			}
			if allowsNewPage(source) != tt.createPage {
				t.Fatalf("allowsNewPage(%q) = %v, want %v", tt.backend, allowsNewPage(source), tt.createPage)
			}
		})
	}
}

func TestNewItemRejectsKeepWorkspaceOnlySource(t *testing.T) {
	data := Data{
		Sources: []run.Source{{Name: "workspace", Backend: keep.BackendWorkspace, Client: &modelTestClient{}}},
		Inputs: map[string]resolve.Input{
			"workspace": newItemTestInput("workspace", "Work", "Time Maps"),
		},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	if m.state != stateList {
		t.Fatalf("state after n = %v, want list", m.state)
	}
	if !strings.Contains(m.status, "no writable task source") {
		t.Fatalf("status = %q, want no writable task source message", m.status)
	}
	if len(m.picker.options) != 0 || len(m.picker.values) != 0 {
		t.Fatalf("picker options = %#v values = %#v, want none", m.picker.options, m.picker.values)
	}
	if strings.Contains(m.View().Content, "Select task backend") {
		t.Fatalf("source picker rendered for non-writable source:\n%s", m.View().Content)
	}
}

func TestNewItemUnknownBackendFailsClosed(t *testing.T) {
	data := Data{
		Sources: []run.Source{{Name: "future", Backend: "future-backend", Client: &modelTestClient{}}},
		Inputs: map[string]resolve.Input{
			"future": newItemTestInput("future", "Inbox", "Time Maps"),
		},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	if m.state != stateList {
		t.Fatalf("state after n = %v, want list", m.state)
	}
	if !strings.Contains(m.status, "no writable task source") {
		t.Fatalf("status = %q, want no writable task source message", m.status)
	}
	if len(m.picker.options) != 0 || len(m.picker.values) != 0 {
		t.Fatalf("picker options = %#v values = %#v, want none", m.picker.options, m.picker.values)
	}
}

func TestNewItemSourcePickerOmitsNonWritableBackends(t *testing.T) {
	data := Data{
		Sources: []run.Source{
			{Name: "local", Backend: tasksqlite.Backend, Client: &modelTestClient{}},
			{Name: "workspace", Backend: keep.BackendWorkspace, Client: &modelTestClient{}},
			{Name: "mystery", Backend: "mystery", Client: &modelTestClient{}},
			{Name: "keep", Backend: keep.BackendPersonal, Client: &modelTestClient{}},
		},
		Inputs: map[string]resolve.Input{
			"local":     newItemTestInput("local", "Inbox", "Time Maps"),
			"workspace": newItemTestInput("workspace", "Work", "Time Maps"),
			"mystery":   newItemTestInput("mystery", "Mystery", "Time Maps"),
			"keep":      newItemTestInput("keep", "Keep", "Time Maps"),
		},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	if m.state != statePickSource {
		t.Fatalf("state after n = %v, want pick-source", m.state)
	}
	if len(m.picker.values) != 2 || m.picker.values[0] != "local" || m.picker.values[1] != "keep" {
		t.Fatalf("source picker values = %#v, want [local keep]", m.picker.values)
	}
	view := m.View().Content
	for _, omitted := range []string{"workspace", "mystery"} {
		if strings.Contains(view, omitted) {
			t.Fatalf("source picker includes non-writable %q:\n%s", omitted, view)
		}
	}

	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.state != statePickPage || m.newSource != "local" {
		t.Fatalf("state/source after pick = (%v, %q), want pick-page local", m.state, m.newSource)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	if m.state != statePickSource {
		t.Fatalf("state after esc from page picker = %v, want pick-source", m.state)
	}
	if len(m.picker.values) != 2 || m.picker.values[0] != "local" || m.picker.values[1] != "keep" {
		t.Fatalf("source picker values after esc = %#v, want [local keep]", m.picker.values)
	}
}

func TestNewItemEscapeFromPagePickerWithSingleWritableSource(t *testing.T) {
	data := Data{
		Sources: []run.Source{
			{Name: "local", Backend: tasksqlite.Backend, Client: &modelTestClient{}},
			{Name: "workspace", Backend: keep.BackendWorkspace, Client: &modelTestClient{}},
		},
		Inputs: map[string]resolve.Input{
			"local":     newItemTestInput("local", "Inbox", "Time Maps"),
			"workspace": newItemTestInput("workspace", "Work", "Time Maps"),
		},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	if m.state != statePickPage || m.newSource != "local" {
		t.Fatalf("state/source after n = (%v, %q), want pick-page local", m.state, m.newSource)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	if m.state != stateList || m.newSource != "" {
		t.Fatalf("state/source after esc = (%v, %q), want list with reset source", m.state, m.newSource)
	}
}

func TestNewItemKeepPersonalRemainsWritable(t *testing.T) {
	data := Data{
		Sources: []run.Source{
			{Name: "local", Backend: tasksqlite.Backend, Client: &modelTestClient{}},
			{Name: "keep", Backend: keep.BackendPersonal, Client: &modelTestClient{}},
		},
		Inputs: map[string]resolve.Input{
			"local": newItemTestInput("local", "Inbox", "Time Maps"),
			"keep":  newItemTestInput("keep", "Work", "Time Maps"),
		},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	if m.state != statePickSource {
		t.Fatalf("state after n = %v, want pick-source", m.state)
	}
	if len(m.picker.values) != 2 || m.picker.values[0] != "local" || m.picker.values[1] != "keep" {
		t.Fatalf("source picker values = %#v, want [local keep]", m.picker.values)
	}
	next, _ = m.Update(runeKey('j'))
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.state != statePickPage || m.newSource != "keep" {
		t.Fatalf("state/source after pick = (%v, %q), want pick-page keep", m.state, m.newSource)
	}
	if len(m.picker.values) != 1 || m.picker.values[0] != "Work" {
		t.Fatalf("keep page picker values = %#v, want [Work]", m.picker.values)
	}
}
