package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/keep"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
	tasksqlite "github.com/aries1980/lodo/internal/sqlite"
)

func lastViewLine(view string) string {
	lines := strings.Split(view, "\n")
	return lines[len(lines)-1]
}

func TestAppliedQueryPersistsAndFilterFooterMatches(t *testing.T) {
	m := modelForTest(context.Background(), listTestData(), nil)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = next.(Model)
	next, _ = m.Update(runeKey('/'))
	m = next.(Model)
	for _, r := range "beta" {
		next, _ = m.Update(runeKey(r))
		m = next.(Model)
	}

	view := m.View().Content
	footer := lastViewLine(view)
	for _, want := range []string{"enter: apply", "esc: clear", "ctrl+u: reset"} {
		if !strings.Contains(footer, want) {
			t.Fatalf("filter footer missing %q: %q", want, footer)
		}
	}
	if strings.Contains(footer, "enter: view") {
		t.Fatalf("filter footer advertises disabled list action: %q", footer)
	}
	if !strings.Contains(strings.Split(view, "\n")[0], "/beta") {
		t.Fatalf("filtering header missing query:\n%s", view)
	}

	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.filtering || m.listFilter != "beta" {
		t.Fatalf("after enter: filtering=%v filter=%q", m.filtering, m.listFilter)
	}
	view = m.View().Content
	lines := strings.Split(view, "\n")
	if !strings.Contains(lines[0], "/beta") {
		t.Fatalf("applied query disappeared after enter: %q", lines[0])
	}
	if !strings.Contains(view, "Beta report") || strings.Contains(view, "Alpha task") {
		t.Fatalf("applied filter not applied after enter:\n%s", view)
	}
	footer = lastViewLine(view)
	if strings.Contains(footer, "enter: apply") || !strings.Contains(footer, "enter: view") {
		t.Fatalf("footer did not return to list actions after apply: %q", footer)
	}
}

func emptyWritableData() Data {
	return Data{
		Sources: []run.Source{{
			Name:    "local",
			Backend: tasksqlite.Backend,
			Client:  &modelTestClient{},
		}},
		Inputs:       map[string]resolve.Input{"local": newItemTestInput("local", "Inbox", "Time Maps")},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
}

func TestEmptyStatesOfferNextValidAction(t *testing.T) {
	t.Run("writable list offers new", func(t *testing.T) {
		m := modelForTest(context.Background(), emptyWritableData(), nil)
		view := m.View().Content
		for _, want := range []string{"No tasks loaded.", "n: new task"} {
			if !strings.Contains(view, want) {
				t.Fatalf("empty writable list missing %q:\n%s", want, view)
			}
		}
		if strings.Contains(view, "i:") {
			t.Fatalf("empty clean list advertises issues action:\n%s", view)
		}
		next, _ := m.Update(runeKey('n'))
		if next.(Model).state != statePickPage {
			t.Fatalf("n from empty writable list did not open picker: state=%v", next.(Model).state)
		}
	})

	t.Run("excluded tasks offer issues", func(t *testing.T) {
		data := Data{
			Issues: []resolve.Issue{
				{Kind: resolve.IssueMissingDuration, Context: "graph work, block abc", Detail: "TODO Without duration"},
				{Kind: resolve.IssueUnknownTimeMap, Context: "graph work, task def", Detail: "time-map:: nope"},
			},
		}
		m := modelForTest(context.Background(), data, nil)
		view := m.View().Content
		for _, want := range []string{"No tasks loaded.", "i: 2 issues"} {
			if !strings.Contains(view, want) {
				t.Fatalf("empty excluded-tasks list missing %q:\n%s", want, view)
			}
		}
		if strings.Contains(view, "n: new task") {
			t.Fatalf("non-writable empty list advertises new action:\n%s", view)
		}
		next, _ := m.Update(runeKey('i'))
		issues := next.(Model)
		if issues.state != stateIssues {
			t.Fatalf("i from empty excluded-tasks list did not open issues: state=%v", issues.state)
		}
		issuesView := issues.View().Content
		for _, want := range []string{"Issues", resolve.IssueMissingDuration, "TODO Without duration", resolve.IssueUnknownTimeMap} {
			if !strings.Contains(issuesView, want) {
				t.Fatalf("issues view missing %q:\n%s", want, issuesView)
			}
		}
		next, _ = issues.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		if next.(Model).state != stateList {
			t.Fatalf("esc from issues did not return to list: state=%v", next.(Model).state)
		}
	})

	t.Run("no matches offer escape", func(t *testing.T) {
		m := modelForTest(context.Background(), listTestData(), nil)
		next, _ := m.Update(runeKey('/'))
		m = next.(Model)
		for _, r := range "zzzz" {
			next, _ = m.Update(runeKey(r))
			m = next.(Model)
		}
		view := m.View().Content
		for _, want := range []string{"No tasks match the current filter.", "Esc: clear filter"} {
			if !strings.Contains(view, want) {
				t.Fatalf("no-match view missing %q:\n%s", want, view)
			}
		}
		if strings.Contains(view, "n: new task") || strings.Contains(view, "i:") {
			t.Fatalf("no-match view advertises other actions:\n%s", view)
		}
		next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		if got := next.(Model); got.listFilter != "" || got.filtering || len(got.visibleTasks()) != 5 {
			t.Fatalf("esc did not clear no-match filter: filter=%q filtering=%v visible=%d", got.listFilter, got.filtering, len(got.visibleTasks()))
		}
	})

	t.Run("non-writable empty list advertises no action", func(t *testing.T) {
		data := Data{
			Sources: []run.Source{{Name: "workspace", Backend: keep.BackendWorkspace}},
		}
		m := modelForTest(context.Background(), data, nil)
		view := m.View().Content
		if !strings.Contains(view, "No tasks loaded.") {
			t.Fatalf("empty non-writable view missing message:\n%s", view)
		}
		if strings.Contains(view, "n: new task") || strings.Contains(view, "i:") {
			t.Fatalf("non-writable empty view advertises disabled action:\n%s", view)
		}
	})
}

func TestPickerLiteralInputModePermitsReservedCharacters(t *testing.T) {
	m := pickerTestModel(t, "Quarter", "j-list", "Work")
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 12})
	m = next.(Model)
	next, _ = m.Update(runeKey('n'))
	m = next.(Model)

	next, _ = m.Update(runeKey('j'))
	m = next.(Model)
	if m.picker.cursor != 1 {
		t.Fatalf("outside literal mode j did not navigate: cursor=%d", m.picker.cursor)
	}
	next, _ = m.Update(runeKey('k'))
	m = next.(Model)
	if m.picker.cursor != 0 {
		t.Fatalf("outside literal mode k did not navigate: cursor=%d", m.picker.cursor)
	}

	m = pickerTestModel(t, "Quarter", "j-list", "Work")
	next, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 12})
	m = next.(Model)
	next, _ = m.Update(runeKey('n'))
	m = next.(Model)
	next, _ = m.Update(runeKey('/'))
	m = next.(Model)
	if !m.picker.literal {
		t.Fatalf("slash did not enter literal input mode: query=%q", m.picker.query)
	}
	for _, r := range "qjkgG?/" {
		next, _ = m.Update(runeKey(r))
		m = next.(Model)
	}
	if m.picker.query != "qjkgG?/" {
		t.Fatalf("literal query = %q, want %q", m.picker.query, "qjkgG?/")
	}
	if m.state != statePickPage || m.helpOpen {
		t.Fatalf("literal reserved keys changed state: state=%v helpOpen=%v", m.state, m.helpOpen)
	}
	view := m.View().Content
	if !strings.Contains(view, "Filter (literal): qjkgG?/") {
		t.Fatalf("literal mode not shown in view:\n%s", view)
	}
	footer := lastViewLine(view)
	if strings.Contains(footer, "?: help") || strings.Contains(footer, "q: quit") {
		t.Fatalf("literal mode footer advertises unavailable actions: %q", footer)
	}

	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	if m.picker.query != "" || m.picker.literal || m.state != statePickPage {
		t.Fatalf("esc in literal mode: query=%q literal=%v state=%v", m.picker.query, m.picker.literal, m.state)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	if m.state != stateList {
		t.Fatalf("second esc left state %v, want list", m.state)
	}
}

func TestPasteDuringHelpDoesNotAlterPickerState(t *testing.T) {
	m := pagePickerTestModel(t, &modelTestClient{}, "Inbox", "Projects")
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 12})
	m = next.(Model)
	next, _ = m.Update(runeKey('j'))
	m = next.(Model)
	if m.picker.cursor != 1 {
		t.Fatalf("precondition cursor = %d, want 1", m.picker.cursor)
	}
	beforeQuery := m.picker.query
	beforeCursor := m.picker.cursor
	beforeLiteral := m.picker.literal

	next, _ = m.Update(runeKey('?'))
	m = next.(Model)
	if !m.helpOpen {
		t.Fatal("? did not open picker help")
	}
	next, _ = m.Update(tea.PasteMsg{Content: "Polluted"})
	m = next.(Model)
	if !m.helpOpen {
		t.Fatal("paste closed help overlay")
	}
	if m.state != statePickPage || m.picker.query != beforeQuery || m.picker.cursor != beforeCursor || m.picker.literal != beforeLiteral {
		t.Fatalf("paste during help altered picker: state=%v query=%q cursor=%d literal=%v",
			m.state, m.picker.query, m.picker.cursor, m.picker.literal)
	}
}

func TestPickerLiteralInputAllowsSpaceFromEmptyQuery(t *testing.T) {
	m := pickerTestModel(t, "Inbox", "Work")
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	next, _ = m.Update(runeKey('/'))
	m = next.(Model)
	next, _ = m.Update(runeKey(' '))
	m = next.(Model)
	if m.picker.query != " " {
		t.Fatalf("literal mode space from empty query = %q, want one space", m.picker.query)
	}
}
