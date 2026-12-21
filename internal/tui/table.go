package tui

import (
	"strings"

	"charm.land/bubbles/v2/table"
	"charm.land/lipgloss/v2"

	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/termtext"
	"github.com/aries1980/lodo/internal/theme"
)

type columnKey int

const (
	colTask columnKey = iota
	colPage
	colGraph
	colDuration
	colTimeMaps
	colPri
	colDeadline
)

type columnSpec struct {
	key             columnKey
	title           string
	min             int
	pref            int
	flexible        bool
	optional        bool
	onlyMultiSource bool
	dropRank        int
}

var baseColumnSpecs = []columnSpec{
	{key: colTask, title: "Task", min: 12, flexible: true},
	{key: colPage, title: "Page", min: 8, pref: 12},
	{key: colGraph, title: "Graph", min: 7, pref: 10, optional: true, onlyMultiSource: true, dropRank: 4},
	{key: colDuration, title: "Duration", min: 8, pref: 9},
	{key: colTimeMaps, title: "Time Maps", min: 10, pref: 16, optional: true, dropRank: 3},
	{key: colPri, title: "Pri", min: 3, pref: 4, optional: true, dropRank: 2},
	{key: colDeadline, title: "Deadline", min: 10, pref: 10, optional: true, dropRank: 1},
}

type tableColumn struct {
	key   columnKey
	title string
	width int
}

type tableLayout struct {
	columns []tableColumn
	padding int
}

func multiSourceData(data Data) bool {
	if len(data.Sources) > 1 {
		return true
	}
	if len(data.Sources) == 0 {
		graphs := map[string]struct{}{}
		for _, t := range data.Tasks {
			if t.Graph != "" {
				graphs[t.Graph] = struct{}{}
			}
		}
		return len(graphs) > 1
	}
	return false
}

func renderedMinWidth(specs []columnSpec, pad int) int {
	total := 0
	for _, s := range specs {
		total += s.min + 2*pad
	}
	return total
}

func layoutTable(width int, multiSource bool) tableLayout {
	if width <= 0 {
		width = 80
	}
	specs := make([]columnSpec, 0, len(baseColumnSpecs))
	for _, s := range baseColumnSpecs {
		if s.onlyMultiSource && !multiSource {
			continue
		}
		specs = append(specs, s)
	}
	pad := 1
	if width < 24 {
		pad = 0
	}
	for renderedMinWidth(specs, pad) > width {
		drop := -1
		bestRank := 1 << 30
		for i, s := range specs {
			if s.optional && s.dropRank < bestRank {
				bestRank = s.dropRank
				drop = i
			}
		}
		if drop < 0 {
			break
		}
		specs = append(specs[:drop], specs[drop+1:]...)
	}
	if pad > 0 && renderedMinWidth(specs, pad) > width {
		pad = 0
	}
	n := len(specs)
	budget := width - 2*pad*n
	if budget < n {
		if pad == 1 {
			pad = 0
			budget = width
		}
		if budget < n {
			budget = n
		}
	}
	widths := make([]int, n)
	flexIdx := -1
	minNonFlex, prefNonFlex := 0, 0
	for i, s := range specs {
		if s.flexible {
			flexIdx = i
			widths[i] = s.min
			continue
		}
		widths[i] = s.min
		minNonFlex += s.min
		prefNonFlex += s.pref
	}
	if flexIdx < 0 {
		flexIdx = n - 1
	}
	taskMin := specs[flexIdx].min
	if budget < minNonFlex+taskMin {
		taskWidth := budget - (n - 1)
		if taskWidth > taskMin {
			taskWidth = taskMin
		}
		if taskWidth < 1 {
			taskWidth = 1
		}
		remaining := budget - taskWidth
		for i := range specs {
			if i == flexIdx {
				continue
			}
			widths[i] = 1
			remaining--
		}
		for remaining > 0 {
			progress := false
			for i, s := range specs {
				if i == flexIdx || remaining == 0 {
					continue
				}
				if widths[i] < s.min {
					widths[i]++
					remaining--
					progress = true
				}
			}
			if !progress {
				break
			}
		}
		if remaining > 0 {
			taskWidth += remaining
		}
		widths[flexIdx] = taskWidth
	} else {
		nonFlexBudget := budget - taskMin
		if nonFlexBudget < minNonFlex {
			nonFlexBudget = minNonFlex
		}
		extra := nonFlexBudget - minNonFlex
		if maxExtra := prefNonFlex - minNonFlex; extra > maxExtra {
			extra = maxExtra
		}
		if extra < 0 {
			extra = 0
		}
		for extra > 0 {
			progress := false
			for i, s := range specs {
				if s.flexible {
					continue
				}
				if widths[i] < s.pref {
					widths[i]++
					extra--
					progress = true
					if extra == 0 {
						break
					}
				}
			}
			if !progress {
				break
			}
		}
		nonFlexTotal := 0
		for i, s := range specs {
			if !s.flexible {
				nonFlexTotal += widths[i]
			}
		}
		widths[flexIdx] = budget - nonFlexTotal
		widths[flexIdx] = max(widths[flexIdx], 1)
	}

	total := 0
	for _, w := range widths {
		total += w
	}
	for total > budget {
		progress := false
		for i := n - 1; i >= 0 && total > budget; i-- {
			if i == flexIdx || widths[i] <= 1 {
				continue
			}
			widths[i]--
			total--
			progress = true
		}
		for i := n - 1; i >= 0 && total > budget; i-- {
			if widths[i] <= 1 {
				continue
			}
			widths[i]--
			total--
			progress = true
		}
		if !progress {
			break
		}
	}
	for total < budget {
		widths[flexIdx]++
		total++
	}

	cols := make([]tableColumn, n)
	for i, s := range specs {
		cols[i] = tableColumn{key: s.key, title: s.title, width: widths[i]}
	}
	return tableLayout{columns: cols, padding: pad}
}

func tableColumns(cols []tableColumn) []table.Column {
	out := make([]table.Column, len(cols))
	for i, c := range cols {
		out[i] = table.Column{Title: c.title, Width: c.width}
	}
	return out
}

func cellValue(key columnKey, t model.Task, data *Data) string {
	var value string
	switch key {
	case colTask:
		value = t.Text
		if t.Container {
			value = "[container] " + value
		}
	case colPage:
		if page := data.PageOf[t.ID]; page != "" {
			value = page
		} else {
			value = "—"
		}
	case colGraph:
		if t.Graph != "" {
			value = t.Graph
		} else {
			value = "—"
		}
	case colDuration:
		value = formatDuration(t.Duration)
	case colTimeMaps:
		if len(t.TimeMaps) > 0 {
			value = strings.Join(t.TimeMaps, ", ")
		} else {
			value = "(default)"
		}
	case colPri:
		if t.Priority != "" {
			value = string(t.Priority)
		} else {
			value = "—"
		}
	case colDeadline:
		if t.Deadline != nil {
			value = t.Deadline.String()
		} else {
			value = "—"
		}
	}
	return termtext.Line(value)
}

func (m Model) taskRows(tasks []model.Task) []table.Row {
	rows := make([]table.Row, 0, len(tasks))
	for _, t := range tasks {
		row := make(table.Row, 0, len(m.tableCols))
		for _, c := range m.tableCols {
			value := cellValue(c.key, t, &m.data)
			if c.key == colDuration {
				if cellWidth := lipgloss.Width(value); cellWidth < c.width {
					value = strings.Repeat(" ", c.width-cellWidth) + value
				}
			}
			row = append(row, value)
		}
		rows = append(rows, row)
	}
	return rows
}

func tableStyles(th theme.Theme, pad int) table.Styles {
	s := table.DefaultStyles()
	s.Header = s.Header.Padding(0, pad).BorderStyle(lipgloss.NormalBorder()).BorderBottom(true).Bold(true)
	s.Cell = s.Cell.Padding(0, pad)
	if th.Concrete {
		s.Header = s.Header.Bold(false)
		s.Selected = lipgloss.NewStyle().Reverse(true).Bold(false)
		return s
	}
	border := "8"
	selFg := "15"
	selBg := "8"
	if th.Palette.TableBorder != "" {
		border = th.Palette.TableBorder
	}
	if th.Palette.TableSelFg != "" {
		selFg = th.Palette.TableSelFg
	}
	if th.Palette.TableSelBg != "" {
		selBg = th.Palette.TableSelBg
	}
	s.Header = s.Header.BorderForeground(lipgloss.Color(border))
	s.Selected = s.Selected.Foreground(lipgloss.Color(selFg)).Background(lipgloss.Color(selBg)).Bold(false)
	return s
}

func (m Model) listTableHeight() int {
	status := 0
	if m.status != "" {
		status = 1
	}
	return m.terminalHeight() - 1 - status - 1
}

func (m Model) listCanFit() bool {
	return m.listTableHeight() >= 3
}

func (m *Model) syncTableHeight() {
	h := m.listTableHeight()
	if h < 3 {
		h = 3
	}
	m.table.SetHeight(h)
	if len(m.table.Rows()) > 0 {
		m.table.SetCursor(m.table.Cursor())
	}
}

func (m *Model) applyTableLayout() {
	layout := layoutTable(m.width, multiSourceData(m.data))
	m.tableCols = layout.columns
	m.tablePad = layout.padding
	m.table.SetColumns(tableColumns(layout.columns))
	m.table.SetStyles(tableStyles(m.th, layout.padding))
	m.table.SetWidth(m.width)
	m.table.SetHeight(max(m.listTableHeight(), 3))
	m.table.SetRows(m.taskRows(m.visibleTasks()))
	m.syncTableHeight()
}
