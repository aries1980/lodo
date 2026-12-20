package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/aries1980/lodo/internal/run"
	"github.com/aries1980/lodo/internal/theme"
)

func hasTitle(cols []tableColumn, title string) bool {
	for _, c := range cols {
		if c.title == title {
			return true
		}
	}
	return false
}

func TestTableLayoutResponsiveAndProgressiveColumnDrop(t *testing.T) {
	wideSingle := layoutTable(140, false)
	if !hasTitle(wideSingle.columns, "Page") || hasTitle(wideSingle.columns, "Graph") {
		t.Fatalf("single-source wide columns = %+v, want Page and no Graph", wideSingle.columns)
	}
	if hasTitle(wideSingle.columns, "Deadline") == false || hasTitle(wideSingle.columns, "Time Maps") == false || hasTitle(wideSingle.columns, "Pri") == false {
		t.Fatalf("wide single-source lost optional columns: %+v", wideSingle.columns)
	}
	if wideSingle.columns[0].key != colTask || wideSingle.columns[1].key != colPage {
		t.Fatalf("Page must follow Task, got %+v", wideSingle.columns)
	}
	if wideSingle.columns[0].width < 60 {
		t.Fatalf("wide task column width = %d, want readable slack", wideSingle.columns[0].width)
	}

	wideMulti := layoutTable(140, true)
	idxTask, idxPage, idxGraph := -1, -1, -1
	for i, c := range wideMulti.columns {
		switch c.key {
		case colTask:
			idxTask = i
		case colPage:
			idxPage = i
		case colGraph:
			idxGraph = i
		}
	}
	if idxTask < 0 || idxPage != idxTask+1 || idxGraph != idxPage+1 {
		t.Fatalf("multi-source column order task=%d page=%d graph=%d, want task,page,graph", idxTask, idxPage, idxGraph)
	}

	widths := []int{20, 30, 40, 50, 60, 80, 120}
	for _, width := range widths {
		layout := layoutTable(width, true)
		total := 0
		for _, c := range layout.columns {
			if c.width < 1 {
				t.Fatalf("width %d: column %s width %d < 1", width, c.title, c.width)
			}
			total += c.width + 2*layout.padding
		}
		if total > width {
			t.Fatalf("width %d: rendered columns total %d exceeds terminal", width, total)
		}
	}

	narrow := layoutTable(40, true)
	if got := strings.Join(columnTitles(narrow.columns), ","); got != "Task,Page,Duration" {
		t.Fatalf("narrow 40 columns = %q, want Task,Page,Duration", got)
	}
	mid := layoutTable(50, true)
	if !hasTitle(mid.columns, "Task") || !hasTitle(mid.columns, "Page") || !hasTitle(mid.columns, "Duration") || hasTitle(mid.columns, "Deadline") {
		t.Fatalf("mid 50 columns = %+v", mid.columns)
	}
	if len(layoutTable(80, true).columns) < len(mid.columns) {
		t.Fatalf("wider terminal should keep at least as many columns")
	}
}

func columnTitles(cols []tableColumn) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = c.title
	}
	return out
}

func TestTableShowsPageColumnAndTruncatesCells(t *testing.T) {
	data := listTestData()
	data.Tasks[0].Text = strings.Repeat("Very long task title ", 8)
	data.Sources = []run.Source{{Name: "work"}}
	for i := range data.Tasks {
		data.Tasks[i].Graph = "work"
	}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = next.(Model)
	if !hasTitle(m.tableCols, "Page") || hasTitle(m.tableCols, "Graph") {
		t.Fatalf("single-source columns = %+v", columnTitles(m.tableCols))
	}
	rows := m.table.Rows()
	if len(rows) != len(data.Tasks) {
		t.Fatalf("table rows = %d, want %d", len(rows), len(data.Tasks))
	}
	pageIdx := -1
	for i, c := range m.tableCols {
		if c.key == colPage {
			pageIdx = i
		}
	}
	if pageIdx < 0 {
		t.Fatal("Page column missing")
	}
	if got := rows[0][pageIdx]; got != "Work" {
		t.Fatalf("row 0 page = %q, want Work", got)
	}
	if got := rows[1][pageIdx]; got != "Home" {
		t.Fatalf("row 1 page = %q, want Home", got)
	}
	tableView := m.table.View()
	if !strings.Contains(tableView, "…") {
		t.Fatalf("long task cell not truncated with ellipsis:\n%s", tableView)
	}
	for _, line := range strings.Split(tableView, "\n") {
		if w := lipgloss.Width(line); w > 80 {
			t.Fatalf("table line width %d > 80: %q", w, line)
		}
	}
}

func TestTableNoRenderedLineExceedsTerminalWidth(t *testing.T) {
	for _, width := range []int{20, 30, 40, 60, 80, 120} {
		data := listTestData()
		data.Sources = []run.Source{{Name: "work"}, {Name: "personal"}}
		data.Tasks[0].Text = strings.Repeat("Long task text ", 10)
		m := modelForTest(context.Background(), data, nil)
		next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		m = next.(Model)
		for _, line := range strings.Split(m.table.View(), "\n") {
			if w := lipgloss.Width(line); w > width {
				t.Fatalf("width %d: table line width %d exceeds terminal: %q", width, w, line)
			}
		}
		m.table.SetCursor(0)
		for _, line := range strings.Split(m.table.View(), "\n") {
			if w := lipgloss.Width(line); w > width {
				t.Fatalf("width %d: selected table line width %d exceeds terminal: %q", width, w, line)
			}
		}
	}
}

func TestEmptyListShowsEmptyState(t *testing.T) {
	m := modelForTest(context.Background(), Data{}, nil)
	view := m.View().Content
	if !strings.Contains(view, "No tasks loaded.") {
		t.Fatalf("empty list view missing empty state:\n%s", view)
	}
	next, _ := m.Update(runeKey('/'))
	m = next.(Model)
	for _, r := range "missing" {
		next, _ = m.Update(runeKey(r))
		m = next.(Model)
	}
	view = m.View().Content
	if !strings.Contains(view, "No tasks match the current filter.") {
		t.Fatalf("filtered empty view:\n%s", view)
	}
}

func TestConcreteThemeSelectedRowIsDistinguishable(t *testing.T) {
	data := listTestData()
	m := modelForTest(context.Background(), data, nil)
	lines := strings.Split(m.table.View(), "\n")
	var rowLines []string
	for _, line := range lines {
		if strings.Contains(line, "Alpha task") || strings.Contains(line, "Beta report") {
			rowLines = append(rowLines, line)
		}
	}
	if len(rowLines) < 2 {
		t.Fatalf("rows not rendered:\n%s", m.table.View())
	}
	selected, unselected := rowLines[0], rowLines[1]
	if selected == unselected {
		t.Fatal("selected row indistinguishable from unselected")
	}
	if !strings.Contains(selected, "\x1b[7m") {
		t.Fatalf("concrete selected row lacks reverse fallback: %q", selected)
	}
	if strings.Contains(unselected, "\x1b[7m") {
		t.Fatalf("unselected row contains reverse style: %q", unselected)
	}
	st := stylesFor(theme.For(theme.Concrete))
	if st.err.Render("x") != "x" {
		t.Fatalf("concrete theme unexpectedly styled text")
	}
}

func TestResizeInListRerendersColumnsAndKeepsCursor(t *testing.T) {
	data := listTestData()
	data.Sources = []run.Source{{Name: "work"}, {Name: "personal"}}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 24})
	m = next.(Model)
	if !hasTitle(m.tableCols, "Deadline") || !hasTitle(m.tableCols, "Graph") || !hasTitle(m.tableCols, "Page") {
		t.Fatalf("wide columns = %+v", columnTitles(m.tableCols))
	}
	next, _ = m.Update(runeKey('j'))
	m = next.(Model)
	if _, id, _ := m.taskAtCursor(); id != "t2" {
		t.Fatalf("cursor = %q, want t2", id)
	}
	next, _ = m.Update(tea.WindowSizeMsg{Width: 40, Height: 24})
	m = next.(Model)
	if got := strings.Join(columnTitles(m.tableCols), ","); got != "Task,Page,Duration" {
		t.Fatalf("narrow columns = %q, want Task,Page,Duration", got)
	}
	if _, id, _ := m.taskAtCursor(); id != "t2" {
		t.Fatalf("cursor after narrow resize = %q, want t2", id)
	}
	for _, line := range strings.Split(m.table.View(), "\n") {
		if w := lipgloss.Width(line); w > 40 {
			t.Fatalf("narrow resized line width %d > 40: %q", w, line)
		}
	}
	next, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 24})
	m = next.(Model)
	if !hasTitle(m.tableCols, "Deadline") || !hasTitle(m.tableCols, "Time Maps") || !hasTitle(m.tableCols, "Page") {
		t.Fatalf("columns did not return on wide resize: %+v", columnTitles(m.tableCols))
	}
	if _, id, _ := m.taskAtCursor(); id != "t2" {
		t.Fatalf("cursor after wide resize = %q, want t2", id)
	}
}
