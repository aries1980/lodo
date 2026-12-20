package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/keep"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
	tasksqlite "github.com/aries1980/lodo/internal/sqlite"
)

func pickerTestModel(t *testing.T, pages ...string) Model {
	t.Helper()
	client := &modelTestClient{}
	input := newItemTestInput("local", append(append([]string(nil), pages...), "Time Maps")...)
	data := Data{
		Sources:      []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: client}},
		Inputs:       map[string]resolve.Input{"local": input},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	return modelForTest(context.Background(), data, nil)
}

func TestPickerFilterTypingPasteBackspaceAndEscape(t *testing.T) {
	m := pickerTestModel(t, "Inbox", "Projects", "Work")
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 12})
	m = next.(Model)
	next, _ = m.Update(runeKey('n'))
	m = next.(Model)
	if m.state != statePickPage {
		t.Fatalf("state after n = %v", m.state)
	}

	for _, r := range "pro" {
		next, _ = m.Update(runeKey(r))
		m = next.(Model)
	}
	if got := m.picker.filtered(); len(got) != 1 || got[0].label != "Projects" {
		t.Fatalf("filtered entries after typing = %#v", got)
	}
	view := m.View().Content
	if !strings.Contains(view, "Filter: pro") || !strings.Contains(view, "(1 of 3)") || !strings.Contains(view, "> Projects") {
		t.Fatalf("filtered picker view:\n%s", view)
	}
	if strings.Contains(view, "> Inbox") || strings.Contains(view, "> Work") {
		t.Fatalf("unmatched options rendered:\n%s", view)
	}

	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	m = next.(Model)
	if m.picker.query != "pr" {
		t.Fatalf("query after backspace = %q, want pr", m.picker.query)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	if m.picker.query != "" || m.state != statePickPage {
		t.Fatalf("first esc: query=%q state=%v, want cleared query staying in picker", m.picker.query, m.state)
	}
	next, _ = m.Update(tea.PasteMsg{Content: "WORK"})
	m = next.(Model)
	if m.picker.query != "WORK" {
		t.Fatalf("query after paste = %q, want WORK", m.picker.query)
	}
	if got := m.picker.filtered(); len(got) != 1 || got[0].label != "Work" {
		t.Fatalf("filtered entries after paste = %#v", got)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	if m.state != stateList {
		t.Fatalf("second esc from empty query left state %v, want list", m.state)
	}
}

func TestPickerNavigationKeysAndHeightClipping(t *testing.T) {
	pages := make([]string, 0, 50)
	for i := 0; i < 50; i++ {
		pages = append(pages, fmt.Sprintf("Page %02d", i))
	}
	m := pickerTestModel(t, pages...)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 8})
	m = next.(Model)
	next, _ = m.Update(runeKey('n'))
	m = next.(Model)
	next, _ = m.Update(runeKey('/'))
	m = next.(Model)
	_ = next
	// "/" is literal filter text in the picker; clear it again.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)

	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	m = next.(Model)
	if m.picker.cursor != len(m.picker.options)-1 {
		t.Fatalf("cursor after end = %d, want %d", m.picker.cursor, len(m.picker.options)-1)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyHome})
	m = next.(Model)
	if m.picker.cursor != 0 {
		t.Fatalf("cursor after home = %d, want 0", m.picker.cursor)
	}
	next, _ = m.Update(runeKey('G'))
	m = next.(Model)
	if m.picker.cursor != len(m.picker.options)-1 {
		t.Fatalf("cursor after G = %d, want last", m.picker.cursor)
	}
	next, _ = m.Update(runeKey('g'))
	m = next.(Model)
	if m.picker.cursor != 0 {
		t.Fatalf("cursor after g = %d, want 0", m.picker.cursor)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	m = next.(Model)
	if m.picker.cursor == 0 {
		t.Fatal("pgdown did not move cursor")
	}
	paged := m.picker.cursor
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyPgUp})
	m = next.(Model)
	if m.picker.cursor >= paged || m.picker.cursor != 0 {
		t.Fatalf("cursor after pgup = %d, want 0 (was %d)", m.picker.cursor, paged)
	}
	next, _ = m.Update(runeKey('j'))
	m = next.(Model)
	if m.picker.cursor != 1 {
		t.Fatalf("cursor after j = %d, want 1", m.picker.cursor)
	}

	m.picker.appendQuery("Page 4")
	next, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 6})
	m = next.(Model)
	view := m.View().Content
	if got := len(strings.Split(view, "\n")); got > m.height {
		t.Fatalf("filtered picker view has %d lines, height %d:\n%s", got, m.height, view)
	}
	selected := m.picker.filtered()[m.picker.cursor].label
	if !strings.Contains(view, "> "+selected) {
		t.Fatalf("selected entry %q not visible:\n%s", selected, view)
	}
}

func TestPickerEmptyFilteredListIsGraceful(t *testing.T) {
	data := Data{
		Sources: []run.Source{{Name: "keep", Backend: keep.BackendPersonal, Client: &modelTestClient{}}},
		Inputs: map[string]resolve.Input{
			"keep": newItemTestInput("keep", "Inbox", "Work", "Time Maps"),
		},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	for _, r := range "zzzz" {
		next, _ = m.Update(runeKey(r))
		m = next.(Model)
	}
	view := m.View().Content
	if !strings.Contains(view, "0 of") || !strings.Contains(view, "no matches") {
		t.Fatalf("empty filtered view:\n%s", view)
	}
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil || next.(Model).state != statePickPage {
		t.Fatalf("enter on empty filter: cmd=%v state=%v", cmd != nil, next.(Model).state)
	}
}

func TestSourcePickerUsesSharedFilter(t *testing.T) {
	data := Data{
		Sources: []run.Source{
			{Name: "local", Backend: tasksqlite.Backend, Client: &modelTestClient{}},
			{Name: "work", Backend: tasksqlite.Backend, Client: &modelTestClient{}},
		},
		Inputs: map[string]resolve.Input{
			"local": newItemTestInput("local", "Inbox", "Time Maps"),
			"work":  newItemTestInput("work", "Work", "Time Maps"),
		},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	if m.state != statePickSource {
		t.Fatalf("state after n = %v", m.state)
	}
	for _, r := range "wor" {
		next, _ = m.Update(runeKey(r))
		m = next.(Model)
	}
	if got := m.picker.filtered(); len(got) != 1 || got[0].value != "work" {
		t.Fatalf("filtered sources = %#v", got)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.state != statePickPage || m.newSource != "work" {
		t.Fatalf("after selecting filtered source: state=%v source=%q", m.state, m.newSource)
	}
}

func TestTimeMapPickerUsesSharedFilter(t *testing.T) {
	var gotContent string
	client := &modelTestClient{update: func(_ context.Context, _, content string) error {
		gotContent = content
		return nil
	}}
	data := testData()
	data.Tasks = []model.Task{{ID: "task-1", Text: "Write the note", Duration: 30 * time.Minute}}
	data.Sources = []run.Source{{Name: "", Client: client}}
	data.TimeMaps = []model.TimeMap{{Slug: "deep-work"}, {Slug: "weekends"}}
	m := modelForTest(context.Background(), data, nil)
	m.ops.fetchBlock = func(_ context.Context, data Data, id string) (string, bool, error) {
		return data.Blocks[id].Content, true, nil
	}
	m.state = stateInvalid
	m.selectedID = "task-1"
	m.editedContent = "TODO Write the note\nduration:: 30m\ntime-map:: nope"
	m.issues = []resolve.Issue{{Kind: resolve.IssueUnknownTimeMap, Detail: "nope"}}
	next, _ := m.Update(runeKey('t'))
	m = next.(Model)
	if m.state != stateFixMap || m.picker.options[0] != "(default — clear time-map::)" {
		t.Fatalf("time-map picker state=%v options=%#v", m.state, m.picker.options)
	}
	for _, r := range "deep" {
		next, _ = m.Update(runeKey(r))
		m = next.(Model)
	}
	if got := m.picker.filtered(); len(got) != 1 || got[0].value != "deep-work" {
		t.Fatalf("filtered maps = %#v", got)
	}
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if cmd == nil || m.state != stateSaving {
		t.Fatalf("time-map pick failed: state=%v cmd=%v", m.state, cmd != nil)
	}
	_ = cmd().(saveFinishedMsg)
	if !strings.Contains(gotContent, "time-map:: deep-work") {
		t.Fatalf("saved content = %q", gotContent)
	}
}
