package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/keep"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
	tasksqlite "github.com/aries1980/lodo/internal/sqlite"
)

type writeCounts struct {
	create int
	append int
	update int
	delete int
}

func (c writeCounts) total() int {
	return c.create + c.append + c.update + c.delete
}

func countingTestClient(counts *writeCounts, appended *[]string) *modelTestClient {
	return &modelTestClient{
		createPage: func(_ context.Context, name string) (*graph.Page, error) {
			counts.create++
			return &graph.Page{Name: name}, nil
		},
		appendBlock: func(_ context.Context, page, content string) (*graph.Block, error) {
			counts.append++
			if appended != nil {
				*appended = append(*appended, page+"\n"+content)
			}
			return &graph.Block{UUID: fmt.Sprintf("new-%d", counts.append)}, nil
		},
		update: func(context.Context, string, string) error {
			counts.update++
			return nil
		},
		delete: func(context.Context, string) error {
			counts.delete++
			return nil
		},
	}
}

func duplicateDraftModel(t *testing.T, workInput *resolve.Input, workBackend string) (Model, *writeCounts, *writeCounts, *[]string) {
	t.Helper()
	personalCounts := &writeCounts{}
	workCounts := &writeCounts{}
	var appended []string
	personalClient := countingTestClient(personalCounts, nil)
	workClient := countingTestClient(workCounts, &appended)

	personalInput := newItemTestInput("personal", "Inbox", "Time Maps")
	personalInput.Trees["Inbox"] = []*graph.Block{{
		UUID:      "personal-existing",
		Content:   "TODO Write report\nduration:: 30m",
		Marker:    "TODO",
		PropsText: map[string]any{"duration": "30m"},
	}}
	inputs := map[string]resolve.Input{"personal": personalInput}
	if workInput != nil {
		inputs["work"] = *workInput
	}
	data := Data{
		Sources: []run.Source{
			{Name: "personal", Backend: tasksqlite.Backend, Client: personalClient},
			{Name: "work", Backend: workBackend, Client: workClient},
		},
		Inputs: inputs,
		Tasks: []model.Task{{
			ID:       "personal-existing",
			Text:     "Write report",
			Graph:    "personal",
			Duration: 30 * time.Minute,
		}},
		PageOf:       map[string]string{"personal-existing": "Inbox"},
		GraphOf:      map[string]string{"personal-existing": "personal"},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	path := writeTempTask(t, "TODO Write report\nduration:: 45m")
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		return path, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: path, create: req.create}
		}
	}
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	if m.state != statePickSource {
		t.Fatalf("state after n = %v, want source picker", m.state)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.state != statePickPage || m.newSource != "personal" {
		t.Fatalf("state after personal page pick = %v source=%q", m.state, m.newSource)
	}
	next, editorCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if editorCmd == nil {
		t.Fatal("personal draft editor not launched")
	}
	next, _ = m.Update(editorCmd())
	m = next.(Model)
	if m.state != stateDuplicateConfirm {
		t.Fatalf("duplicate draft state = %v, want duplicate confirm:\n%s", m.state, m.View().Content)
	}
	return m, personalCounts, workCounts, &appended
}

func TestTwoSourceDestinationCancelWritesNothing(t *testing.T) {
	workInput := newItemTestInput("work", "Inbox", "Time Maps")
	m, personal, work, appended := duplicateDraftModel(t, &workInput, tasksqlite.Backend)
	draft := m.editedContent

	next, _ := m.Update(runeKey('d'))
	m = next.(Model)
	if m.state != statePickSource || !m.changingDestination {
		t.Fatalf("state after d = %v changing=%v, want destination source picker", m.state, m.changingDestination)
	}
	next, _ = m.Update(runeKey('j'))
	m = next.(Model)
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if cmd != nil {
		t.Fatalf("selecting source returned command %v, want none", cmd)
	}
	if m.state != statePickPage {
		t.Fatalf("state after selecting work = %v, want page picker", m.state)
	}
	if m.newSource != "personal" || m.newPage != "Inbox" {
		t.Fatalf("proposed source replaced confirmed destination: %q / %q", m.newSource, m.newPage)
	}
	view := m.View().Content
	if !strings.Contains(view, "New task -> work / Inbox") {
		t.Fatalf("breadcrumb missing proposed destination:\n%s", view)
	}
	if !strings.Contains(view, "Enter: use and save") {
		t.Fatalf("destination page picker missing explicit save label:\n%s", view)
	}

	next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	if cmd != nil {
		t.Fatalf("first esc returned command %v, want none", cmd)
	}
	if m.state != statePickSource || !m.changingDestination {
		t.Fatalf("first esc: state=%v changing=%v, want source picker", m.state, m.changingDestination)
	}
	next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	if cmd != nil {
		t.Fatalf("second esc returned command %v, want none", cmd)
	}
	if m.state != stateDuplicateConfirm {
		t.Fatalf("second esc: state=%v, want duplicate confirm\n%s", m.state, m.View().Content)
	}
	if m.changingDestination || m.newSource != "personal" || m.newPage != "Inbox" || m.newPageNew {
		t.Fatalf("cancel destination state: changing=%v source=%q page=%q new=%v", m.changingDestination, m.newSource, m.newPage, m.newPageNew)
	}
	if m.editedContent != draft {
		t.Fatalf("draft after cancel = %q, want %q", m.editedContent, draft)
	}
	if !strings.Contains(m.duplicateWarning, "same text already exists") {
		t.Fatalf("duplicate warning after cancel = %q", m.duplicateWarning)
	}
	view = m.View().Content
	for _, want := range []string{"Duplicate task text", "Warning:", "same text already exists", "New task -> personal / Inbox"} {
		if !strings.Contains(view, want) {
			t.Fatalf("restored duplicate view missing %q:\n%s", want, view)
		}
	}
	if personal.total() != 0 || work.total() != 0 || len(*appended) != 0 {
		t.Fatalf("cancel wrote: personal=%+v work=%+v appended=%v", *personal, *work, *appended)
	}
}

func TestDestinationSourceSelectionWritesOnlyAfterExplicitPageChoice(t *testing.T) {
	workInput := newItemTestInput("work", "Inbox", "Time Maps")
	m, personal, work, appended := duplicateDraftModel(t, &workInput, tasksqlite.Backend)

	next, _ := m.Update(runeKey('d'))
	m = next.(Model)
	next, _ = m.Update(runeKey('j'))
	m = next.(Model)
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if cmd != nil {
		t.Fatalf("source selection returned command %v, want none", cmd)
	}
	if m.state != statePickPage || work.total() != 0 || personal.total() != 0 {
		t.Fatalf("selecting work wrote or left picker: state=%v personal=%+v work=%+v", m.state, *personal, *work)
	}
	if !strings.Contains(m.View().Content, "New task -> work / Inbox") {
		t.Fatalf("destination page picker breadcrumb:\n%s", m.View().Content)
	}

	next, saveCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if saveCmd == nil || m.state != stateSaving {
		t.Fatalf("explicit page choice did not save: state=%v cmd=%v\n%s", m.state, saveCmd != nil, m.View().Content)
	}
	if m.newSource != "work" || m.newPage != "Inbox" || m.lastSource != "work" || m.lastPage != "Inbox" {
		t.Fatalf("committed destination = %q/%q last=%q/%q", m.newSource, m.newPage, m.lastSource, m.lastPage)
	}
	if personal.total() != 0 || work.create != 0 || work.update != 0 || work.delete != 0 {
		t.Fatalf("non-append writes occurred before command: personal=%+v work=%+v", *personal, *work)
	}
	msg, ok := saveCmd().(saveFinishedMsg)
	if !ok || msg.err != nil {
		t.Fatalf("save result = %#v, want success", msg)
	}
	if personal.total() != 0 {
		t.Fatalf("personal writes = %+v, want none", *personal)
	}
	if work.append != 1 || work.create != 0 || work.update != 0 || work.delete != 0 {
		t.Fatalf("work writes = %+v, want one append only", *work)
	}
	wantAppend := "Inbox\nTODO Write report\nduration:: 45m"
	if len(*appended) != 1 || (*appended)[0] != wantAppend {
		t.Fatalf("appended = %v, want [%q]", *appended, wantAppend)
	}
}

func TestDestinationEmptyListAndLookupErrorRestoreDraft(t *testing.T) {
	cases := []struct {
		name        string
		workInput   *resolve.Input
		workBackend string
	}{
		{
			name:        "empty list",
			workInput:   func() *resolve.Input { in := newItemTestInput("work", "Time Maps"); return &in }(),
			workBackend: keep.BackendPersonal,
		},
		{
			name:        "lookup error",
			workInput:   nil,
			workBackend: tasksqlite.Backend,
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			m, personal, work, _ := duplicateDraftModel(t, tt.workInput, tt.workBackend)
			draft := m.editedContent
			warning := m.duplicateWarning
			next, _ := m.Update(runeKey('d'))
			m = next.(Model)
			next, _ = m.Update(runeKey('j'))
			m = next.(Model)
			next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			m = next.(Model)
			if cmd != nil {
				t.Fatalf("failed destination lookup returned command %v, want none", cmd)
			}
			if m.state != stateDuplicateConfirm || m.changingDestination {
				t.Fatalf("failed destination state=%v changing=%v, want restored duplicate confirm", m.state, m.changingDestination)
			}
			if m.editedContent != draft || m.duplicateWarning != warning || m.newSource != "personal" || m.newPage != "Inbox" {
				t.Fatalf("failed destination lost draft/warning/destination: draft=%q warning=%q source=%q page=%q", m.editedContent, m.duplicateWarning, m.newSource, m.newPage)
			}
			if personal.total() != 0 || work.total() != 0 {
				t.Fatalf("failed destination wrote: personal=%+v work=%+v", *personal, *work)
			}
		})
	}
}

func TestPagePickerExactMatchDrivesBreadcrumbFeedbackAndEnter(t *testing.T) {
	newModel := func(t *testing.T) (Model, *editorRequest) {
		t.Helper()
		input := newItemTestInput("local", "Client Work", "Work", "Time Maps")
		data := Data{
			Sources:      []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: &modelTestClient{}}},
			Inputs:       map[string]resolve.Input{"local": input},
			TimeMapsPage: "Time Maps",
			Location:     time.UTC,
		}
		m := modelForTest(context.Background(), data, nil)
		var got editorRequest
		m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
			got = req
			return "", nil
		}
		next, _ := m.Update(runeKey('n'))
		m = next.(Model)
		for _, r := range "Work" {
			next, _ = m.Update(runeKey(r))
			m = next.(Model)
		}
		return m, &got
	}

	t.Run("exact page selected and accepted", func(t *testing.T) {
		m, got := newModel(t)
		entries := m.picker.filtered()
		if len(entries) != 2 || entries[0].label != "Work" || entries[1].label != "Client Work" {
			t.Fatalf("filtered pages = %#v, want Work before Client Work", entries)
		}
		if m.picker.cursor != 0 {
			t.Fatalf("cursor = %d, want 0", m.picker.cursor)
		}
		view := m.View().Content
		if !strings.Contains(view, "New task -> local / Work") || !strings.Contains(view, "Work exists — Enter to use it") {
			t.Fatalf("exact match breadcrumb/feedback missing:\n%s", view)
		}
		next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = next.(Model)
		if m.state != stateList || !m.creating {
			t.Fatalf("accepted exact page state=%v creating=%v", m.state, m.creating)
		}
		if got.target != "local / Work" || m.newPage != "Work" || m.newPageNew {
			t.Fatalf("accepted exact page target=%q page=%q new=%v", got.target, m.newPage, m.newPageNew)
		}
	})

	t.Run("substring entry has matching breadcrumb and no exact message", func(t *testing.T) {
		m, got := newModel(t)
		next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		m = next.(Model)
		if m.picker.cursor != 1 {
			t.Fatalf("cursor = %d, want 1", m.picker.cursor)
		}
		view := m.View().Content
		if !strings.Contains(view, "New task -> local / Client Work") {
			t.Fatalf("breadcrumb does not reflect highlighted row:\n%s", view)
		}
		if strings.Contains(view, "exists —") {
			t.Fatalf("exact-match message shown for substring row:\n%s", view)
		}
		next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if got.target != "local / Client Work" || next.(Model).newPage != "Client Work" {
			t.Fatalf("accepted substring page target=%q page=%q", got.target, next.(Model).newPage)
		}
	})
}

func TestSourcePickerExactMatchAndFilteredBreadcrumb(t *testing.T) {
	data := Data{
		Sources: []run.Source{
			{Name: "Client Work", Backend: tasksqlite.Backend, Client: &modelTestClient{}},
			{Name: "Work", Backend: tasksqlite.Backend, Client: &modelTestClient{}},
		},
		Inputs: map[string]resolve.Input{
			"Client Work": newItemTestInput("Client Work", "Client Inbox", "Time Maps"),
			"Work":        newItemTestInput("Work", "Inbox", "Time Maps"),
		},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	for _, r := range "Work" {
		next, _ = m.Update(runeKey(r))
		m = next.(Model)
	}
	entries := m.picker.filtered()
	if len(entries) != 2 || entries[0].label != "Work" || entries[1].label != "Client Work" {
		t.Fatalf("filtered sources = %#v, want Work before Client Work", entries)
	}
	if view := m.View().Content; !strings.Contains(view, "New task -> Work / …") {
		t.Fatalf("source breadcrumb not derived from filtered entry:\n%s", view)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = next.(Model)
	if view := m.View().Content; !strings.Contains(view, "New task -> Client Work / …") {
		t.Fatalf("source breadcrumb did not follow filtered cursor:\n%s", view)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.state != statePickPage || m.newSource != "Work" {
		t.Fatalf("filtered source pick = state %v source %q, want Work", m.state, m.newSource)
	}
	if view := m.View().Content; !strings.Contains(view, "New task -> Work / Inbox") {
		t.Fatalf("page picker does not use picked filtered source:\n%s", view)
	}
}

func TestDestinationFilteredSourcePickerUsesExactFilteredEntry(t *testing.T) {
	personalCounts := &writeCounts{}
	workCounts := &writeCounts{}
	clientCounts := &writeCounts{}
	personalInput := newItemTestInput("personal", "Inbox", "Time Maps")
	personalInput.Trees["Inbox"] = []*graph.Block{{
		UUID:      "personal-existing",
		Content:   "TODO Write report\nduration:: 30m",
		Marker:    "TODO",
		PropsText: map[string]any{"duration": "30m"},
	}}
	data := Data{
		Sources: []run.Source{
			{Name: "personal", Backend: tasksqlite.Backend, Client: countingTestClient(personalCounts, nil)},
			{Name: "Client Work", Backend: tasksqlite.Backend, Client: countingTestClient(clientCounts, nil)},
			{Name: "Work", Backend: tasksqlite.Backend, Client: countingTestClient(workCounts, nil)},
		},
		Inputs: map[string]resolve.Input{
			"personal":    personalInput,
			"Client Work": newItemTestInput("Client Work", "Client Inbox", "Time Maps"),
			"Work":        newItemTestInput("Work", "Inbox", "Time Maps"),
		},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	path := writeTempTask(t, "TODO Write report\nduration:: 45m")
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		return path, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: path, create: req.create}
		}
	}
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	next, editorCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if editorCmd == nil {
		t.Fatal("personal draft editor not launched")
	}
	next, _ = m.Update(editorCmd())
	m = next.(Model)
	if m.state != stateDuplicateConfirm {
		t.Fatalf("state = %v, want duplicate confirm", m.state)
	}
	next, _ = m.Update(runeKey('d'))
	m = next.(Model)
	for _, r := range "Work" {
		next, _ = m.Update(runeKey(r))
		m = next.(Model)
	}
	entries := m.picker.filtered()
	if len(entries) != 2 || entries[0].label != "Work" || entries[1].label != "Client Work" {
		t.Fatalf("filtered destination sources = %#v, want Work before Client Work", entries)
	}
	if view := m.View().Content; !strings.Contains(view, "New task -> Work / …") {
		t.Fatalf("destination source breadcrumb missing exact entry:\n%s", view)
	}
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if cmd != nil {
		t.Fatalf("selecting filtered source returned command %v, want none", cmd)
	}
	if m.state != statePickPage || m.pendingSource != "Work" || m.newSource != "personal" || m.newPage != "Inbox" {
		t.Fatalf("filtered source selection state=%v pending=%q confirmed=%q/%q", m.state, m.pendingSource, m.newSource, m.newPage)
	}
	if view := m.View().Content; !strings.Contains(view, "New task -> Work / Inbox") {
		t.Fatalf("page picker breadcrumb missing pending source:\n%s", view)
	}
	if personalCounts.total() != 0 || workCounts.total() != 0 || clientCounts.total() != 0 {
		t.Fatalf("selecting filtered source wrote: personal=%+v work=%+v client=%+v", *personalCounts, *workCounts, *clientCounts)
	}
}

func TestNewTaskPreselectsVisibleCursorAfterViewingTask(t *testing.T) {
	data := Data{
		Sources: []run.Source{
			{Name: "local", Backend: tasksqlite.Backend, Client: &modelTestClient{}},
			{Name: "work", Backend: tasksqlite.Backend, Client: &modelTestClient{}},
		},
		Inputs: map[string]resolve.Input{
			"local": newItemTestInput("local", "Inbox", "Projects", "Time Maps"),
			"work":  newItemTestInput("work", "Work", "Inbox", "Time Maps"),
		},
		Tasks: []model.Task{
			{ID: "t1", Text: "Local task", Graph: "local", Duration: 30 * time.Minute},
			{ID: "t2", Text: "Work task", Graph: "work", Duration: 30 * time.Minute},
		},
		PageOf:       map[string]string{"t1": "Inbox", "t2": "Work"},
		GraphOf:      map[string]string{"t1": "local", "t2": "work"},
		Blocks:       map[string]*graph.Block{"t1": {UUID: "t1", Content: "TODO Local task\nduration:: 30m"}, "t2": {UUID: "t2", Content: "TODO Work task\nduration:: 30m"}},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.state != stateView || m.selectedID != "t1" {
		t.Fatalf("enter view: state=%v selected=%q", m.state, m.selectedID)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	next, _ = m.Update(runeKey('j'))
	m = next.(Model)
	if _, id, _ := m.taskAtCursor(); id != "t2" {
		t.Fatalf("visible cursor = %q, want t2", id)
	}
	if m.selectedID != "t1" {
		t.Fatalf("cached selectedID = %q, expected t1 before new task", m.selectedID)
	}
	next, _ = m.Update(runeKey('n'))
	m = next.(Model)
	if m.state != statePickSource {
		t.Fatalf("state after n = %v, want source picker", m.state)
	}
	if got := m.picker.values[m.picker.cursor]; got != "work" {
		t.Fatalf("preselected source = %q, want work from visible cursor", got)
	}
	if view := m.View().Content; !strings.Contains(view, "New task -> work / …") {
		t.Fatalf("source breadcrumb missing work:\n%s", view)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.state != statePickPage || m.newSource != "work" {
		t.Fatalf("page picker state=%v source=%q", m.state, m.newSource)
	}
	if got := m.picker.values[m.picker.cursor]; got != "Work" {
		t.Fatalf("preselected page = %q, want Work from visible cursor", got)
	}
}
