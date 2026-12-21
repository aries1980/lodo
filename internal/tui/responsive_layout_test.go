package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
	"github.com/aries1980/lodo/internal/theme"
)

func visualLayoutData() Data {
	deadline1 := model.CivilDate{Year: 2026, Month: 12, Day: 23}
	deadline2 := model.CivilDate{Year: 2026, Month: 12, Day: 25}
	tasks := []model.Task{
		{
			ID: "draft", Text: "Draft report", Graph: "work",
			Duration: 45 * time.Minute, TimeMaps: []string{"deep-work"},
			Priority: model.PriorityA, Deadline: &deadline1, OutlineOrder: 0,
		},
		{
			ID: "review", Text: "Review report", Graph: "home",
			Duration: 20 * time.Minute, TimeMaps: []string{"default"},
			Priority: model.PriorityB, Deadline: &deadline2, OutlineOrder: 1,
		},
	}
	blocks := map[string]*graph.Block{}
	graphOf := map[string]string{}
	for _, t := range tasks {
		blocks[t.ID] = &graph.Block{UUID: t.ID, Content: "TODO " + t.Text + "\nduration:: 45m"}
		graphOf[t.ID] = t.Graph
	}
	return Data{
		Tasks:    tasks,
		PageOf:   map[string]string{"draft": "Work", "review": "Home"},
		GraphOf:  graphOf,
		Blocks:   blocks,
		Sources:  []run.Source{{Name: "work"}},
		TimeMaps: []model.TimeMap{{Slug: "deep-work"}},
		Issues: []resolve.Issue{
			{Kind: resolve.IssueUnknownTimeMap, Context: "task draft", Detail: "one"},
			{Kind: resolve.IssueUnknownTimeMap, Context: "task review", Detail: "two"},
			{Kind: resolve.IssueUnknownTimeMap, Context: "task review", Detail: "three"},
		},
	}
}

func visualFilteredModel(t *testing.T, data Data, width, height int) Model {
	t.Helper()
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	m = next.(Model)
	next, _ = m.Update(runeKey('/'))
	m = next.(Model)
	for _, r := range "report" {
		next, _ = m.Update(runeKey(r))
		m = next.(Model)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	for i := 0; i < 2; i++ {
		next, _ = m.Update(runeKey('s'))
		m = next.(Model)
	}
	return m
}

func TestListFitsMockupLayoutsAndKeepsPrimaryActions(t *testing.T) {
	m := visualFilteredModel(t, visualLayoutData(), 80, 24)
	view := m.View().Content
	assertViewFits(t, view, 80, 24)
	lines := strings.Split(view, "\n")
	header, footer := lines[0], lines[len(lines)-1]
	for _, want := range []string{"Tasks", "2 of 2", "/report", "sort: priority", "i 3 issues"} {
		if !strings.Contains(header, want) {
			t.Fatalf("80-column header missing %q: %q", want, header)
		}
	}
	for _, want := range []string{
		"enter: view", "n: new", "e: edit", "/: filter", "s: sort", "r: reload", "?: help",
	} {
		if !strings.Contains(footer, want) {
			t.Fatalf("80-column footer missing %q: %q", want, footer)
		}
	}
	if !strings.HasSuffix(footer, "?: help") {
		t.Fatalf("80-column footer must end with help: %q", footer)
	}

	next, _ := m.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	narrow := next.(Model)
	narrowView := narrow.View().Content
	assertViewFits(t, narrowView, 40, 10)
	lines = strings.Split(narrowView, "\n")
	header, footer = lines[0], lines[len(lines)-1]
	for _, want := range []string{"Tasks", "2/2", "/report", "by pri", "i 3 issues"} {
		if !strings.Contains(header, want) {
			t.Fatalf("40-column header missing %q: %q", want, header)
		}
	}
	for _, want := range []string{"enter: view", "n: new", "/: filter", "?: help"} {
		if !strings.Contains(footer, want) {
			t.Fatalf("40-column footer missing %q: %q", want, footer)
		}
	}
	if !strings.HasSuffix(footer, "?: help") {
		t.Fatalf("40-column footer must end with help: %q", footer)
	}
}

func TestHelpListsAllActionsFromFooter(t *testing.T) {
	m := modelForTest(context.Background(), listTestData(), nil)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = next.(Model)
	footer := strings.Split(m.View().Content, "\n")
	last := footer[len(footer)-1]
	for _, want := range []string{"enter: view", "n: new", "e: edit", "/: filter", "s: sort", "r: reload"} {
		if !strings.Contains(last, want) {
			t.Fatalf("list footer missing reversible action %q: %q", want, last)
		}
	}
	next, _ = m.Update(runeKey('?'))
	help := next.(Model).View().Content
	for _, want := range []string{
		"enter: view selected task", "n: new task", "e: edit in $EDITOR",
		"/: filter (esc clears)", "s: cycle sort mode", "r: reload",
		"c: complete task", "d: delete task", "q: quit", "up/down/j/k: move",
		"home/end/g/G: first/last", "pgup/pgdn: page", "?: help",
	} {
		if !strings.Contains(help, want) {
			t.Fatalf("help overlay missing %q:\n%s", want, help)
		}
	}
}

func TestLongTitlesWrapInConfirmations(t *testing.T) {
	longTitle := "Prepare the quarterly planning report for the international operations team"
	data := listTestData()
	data.Tasks = []model.Task{{ID: "t1", Text: longTitle, Graph: "work", Duration: 45 * time.Minute}}
	data.PageOf = map[string]string{"t1": "Work"}
	data.GraphOf = map[string]string{"t1": "work"}
	data.Blocks = map[string]*graph.Block{
		"t1": {UUID: "t1", Content: "TODO " + longTitle + "\nduration:: 45m"},
	}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	m = next.(Model)

	normalized := func(s string) string {
		return strings.Join(strings.Fields(s), " ")
	}
	next, _ = m.Update(runeKey('c'))
	complete := next.(Model)
	completeView := complete.View().Content
	assertViewFits(t, completeView, 40, 10)
	for _, want := range []string{
		"Complete task — confirmation", "Complete", "quarterly", "international", "operations",
		"Source: work", "Page: Work", "DONE", "removes it from the Task list",
		"y: complete", "esc/n: cancel",
	} {
		if !strings.Contains(normalized(completeView), want) {
			t.Fatalf("complete confirmation missing %q:\n%s", want, completeView)
		}
	}
	if strings.Contains(completeView, "…") {
		t.Fatalf("complete confirmation hid long title behind ellipsis:\n%s", completeView)
	}

	next, _ = m.Update(runeKey('d'))
	deleteConfirm := next.(Model)
	deleteView := deleteConfirm.View().Content
	assertViewFits(t, deleteView, 40, 10)
	for _, want := range []string{
		"Delete task — confirmation", "Delete", "quarterly", "international", "operations",
		"Source: work", "Page: Work", "removes the block", "Affected descendants",
		"y: delete", "esc/n: cancel",
	} {
		if !strings.Contains(normalized(deleteView), want) {
			t.Fatalf("delete confirmation missing %q:\n%s", want, deleteView)
		}
	}
	if strings.Contains(deleteView, "…") {
		t.Fatalf("delete confirmation hid long title behind ellipsis:\n%s", deleteView)
	}
}

func TestWideAndCombiningCharactersFitAndTruncateCleanly(t *testing.T) {
	if got := fitWidth("你好世界", 5); lipgloss.Width(got) > 5 || lipgloss.Width(got) < 4 {
		t.Fatalf("fitWidth wide = %q width %d, want <= 5 without breaking wide cells", got, lipgloss.Width(got))
	}
	got := fitWidth("e\u0301e\u0301e\u0301", 2)
	if lipgloss.Width(got) > 2 {
		t.Fatalf("fitWidth combining = %q width %d > 2", got, lipgloss.Width(got))
	}
	if !strings.HasPrefix(got, "e\u0301") || !strings.HasSuffix(got, "…") {
		t.Fatalf("fitWidth combining split grapheme: %q", got)
	}
	for _, chunk := range wrapLine("你好世界e\u0301你好世界", 5) {
		if lipgloss.Width(chunk) > 5 {
			t.Fatalf("wrapLine chunk %q width %d > 5", chunk, lipgloss.Width(chunk))
		}
	}

	title := "報告書e\u0301作成😀 international 報告書e\u0301作成😀 operations"
	data := listTestData()
	data.Tasks = []model.Task{{ID: "t1", Text: title, Graph: "work", Duration: 30 * time.Minute}}
	data.PageOf = map[string]string{"t1": "報告書"}
	data.GraphOf = map[string]string{"t1": "work"}
	data.Blocks = map[string]*graph.Block{
		"t1": {UUID: "t1", Content: "TODO " + title + "\nduration:: 30m"},
	}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	m = next.(Model)
	next, _ = m.Update(runeKey('c'))
	view := next.(Model).View().Content
	assertViewFits(t, view, 40, 10)
	normalized := strings.Join(strings.Fields(view), " ")
	if !strings.Contains(normalized, strings.Join(strings.Fields(title), " ")) {
		t.Fatalf("wrapped wide/combining title lost text:\n%s", view)
	}

	headerModel := modelForTest(context.Background(), visualLayoutData(), nil)
	next, _ = headerModel.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	headerModel = next.(Model)
	headerModel.listFilter = "報告書e\u0301" + strings.Repeat("作成", 10)
	headerModel.refreshList(headerModel.currentTaskID())
	headerView := headerModel.View().Content
	assertViewFits(t, headerView, 40, 10)
	headerLine := strings.Split(headerView, "\n")[0]
	if !strings.Contains(headerLine, "i 3 issues") {
		t.Fatalf("wide query dropped issue shortcut: %q", headerLine)
	}
	if !strings.Contains(headerLine, "/報告書e\u0301") {
		t.Fatalf("wide query not reserved in header: %q", headerLine)
	}
}

func TestThemeModesKeepHierarchyAndFit(t *testing.T) {
	for _, name := range []string{theme.Concrete, theme.Monokai, "solarized-light"} {
		t.Run(name, func(t *testing.T) {
			m := NewModel(context.Background(), visualLayoutData(), nil, theme.For(name))
			next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
			m = next.(Model)
			next, _ = m.Update(runeKey('/'))
			m = next.(Model)
			for _, r := range "report" {
				next, _ = m.Update(runeKey(r))
				m = next.(Model)
			}
			next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			m = next.(Model)
			view := m.View().Content
			assertViewFits(t, view, 80, 24)
			lines := strings.Split(view, "\n")
			header, footer := lines[0], lines[len(lines)-1]
			if name == theme.Concrete {
				if strings.Contains(header, "\x1b[") {
					t.Fatalf("concrete header unexpectedly styled: %q", header)
				}
				if strings.Contains(footer, "\x1b[") {
					t.Fatalf("concrete footer unexpectedly styled: %q", footer)
				}
				selected := ""
				for _, line := range lines {
					if strings.Contains(line, "Draft report") {
						selected = line
						break
					}
				}
				if !strings.Contains(selected, "\x1b[7m") {
					t.Fatalf("concrete selected row lacks reverse: %q", selected)
				}
			} else {
				if !strings.Contains(header, "\x1b[") {
					t.Fatalf("styled theme header has no ANSI emphasis: %q", header)
				}
				if !strings.Contains(header, m.st.title.Render("Tasks")) {
					t.Fatalf("styled header missing title emphasis: %q", header)
				}
				if !strings.Contains(header, m.st.dim.Render("2 of 2")) {
					t.Fatalf("styled header missing dim count: %q", header)
				}
				if !strings.Contains(header, m.st.select_.Render("/report")) {
					t.Fatalf("styled header missing active query: %q", header)
				}
				if !strings.Contains(footer, m.st.select_.Render("enter")) {
					t.Fatalf("styled footer missing emphasised key: %q", footer)
				}
			}

			next, _ = m.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
			narrow := next.(Model)
			assertViewFits(t, narrow.View().Content, 40, 10)
			next, _ = narrow.Update(runeKey('?'))
			assertViewFits(t, next.(Model).View().Content, 40, 10)
			next, _ = next.(Model).Update(runeKey('?'))
			next, _ = next.(Model).Update(runeKey('c'))
			assertViewFits(t, next.(Model).View().Content, 40, 10)
		})
	}
}

func TestDurationRightAlignedAndPaddingReducedBeforeTaskText(t *testing.T) {
	tight := layoutTable(33, false)
	if tight.padding != 0 {
		t.Fatalf("tight layout padding = %d, want 0 before shrinking task text", tight.padding)
	}
	total := 0
	for _, c := range tight.columns {
		total += c.width + 2*tight.padding
	}
	if total > 33 {
		t.Fatalf("tight layout width = %d > 33", total)
	}
	if layoutTable(40, false).padding != 1 {
		t.Fatal("40-column layout should keep normal padding")
	}

	m := modelForTest(context.Background(), visualLayoutData(), nil)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = next.(Model)
	rows := m.taskRows(m.visibleTasks())
	durationIdx := -1
	durationWidth := 0
	for i, c := range m.tableCols {
		if c.key == colDuration {
			durationIdx = i
			durationWidth = c.width
		}
	}
	if durationIdx < 0 {
		t.Fatal("Duration column missing at 80 columns")
	}
	cell := rows[0][durationIdx]
	if !strings.HasSuffix(cell, "45m") {
		t.Fatalf("duration cell = %q, want suffix 45m", cell)
	}
	if want := strings.Repeat(" ", durationWidth-lipgloss.Width("45m")); !strings.HasPrefix(cell, want) {
		t.Fatalf("duration cell = %q, want %d leading spaces", cell, len(want))
	}
}
