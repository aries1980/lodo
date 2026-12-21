package tui

import (
	"slices"
	"strings"

	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/termtext"
)

type sortMode int

const (
	sortOutline sortMode = iota
	sortDeadline
	sortPriority
	sortDuration
	sortPage
)

func (s sortMode) String() string {
	switch s {
	case sortDeadline:
		return "deadline"
	case sortPriority:
		return "priority"
	case sortDuration:
		return "duration"
	case sortPage:
		return "page"
	default:
		return "outline"
	}
}

func (s sortMode) short() string {
	switch s {
	case sortDeadline:
		return "deadline"
	case sortPriority:
		return "pri"
	case sortDuration:
		return "dur"
	case sortPage:
		return "page"
	default:
		return "outline"
	}
}

func (s sortMode) next() sortMode {
	switch s {
	case sortOutline:
		return sortDeadline
	case sortDeadline:
		return sortPriority
	case sortPriority:
		return sortDuration
	case sortDuration:
		return sortPage
	default:
		return sortOutline
	}
}

func filterTasks(tasks []model.Task, pageOf map[string]string, query string) []model.Task {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return tasks
	}
	out := make([]model.Task, 0, len(tasks))
	for _, t := range tasks {
		page := pageOf[t.ID]
		haystack := strings.ToLower(t.Text + "\n" + page + "\n" + t.Graph)
		if strings.Contains(haystack, q) {
			out = append(out, t)
		}
	}
	return out
}

func sortTasks(tasks []model.Task, pageOf map[string]string, mode sortMode) []model.Task {
	out := slices.Clone(tasks)
	switch mode {
	case sortDeadline:
		slices.SortStableFunc(out, func(a, b model.Task) int {
			switch {
			case a.Deadline == nil && b.Deadline == nil:
				return 0
			case a.Deadline == nil:
				return 1
			case b.Deadline == nil:
				return -1
			default:
				return a.Deadline.Compare(*b.Deadline)
			}
		})
	case sortPriority:
		slices.SortStableFunc(out, func(a, b model.Task) int {
			return compareInt(a.Priority.Rank(), b.Priority.Rank())
		})
	case sortDuration:
		slices.SortStableFunc(out, func(a, b model.Task) int {
			return compareInt64(int64(a.Duration), int64(b.Duration))
		})
	case sortPage:
		slices.SortStableFunc(out, func(a, b model.Task) int {
			return strings.Compare(strings.ToLower(pageOf[a.ID]), strings.ToLower(pageOf[b.ID]))
		})
	}
	return out
}

func compareInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func compareInt64(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func (m Model) visibleTasks() []model.Task {
	filtered := filterTasks(m.data.Tasks, m.data.PageOf, m.listFilter)
	return sortTasks(filtered, m.data.PageOf, m.sortMode)
}

func (m *Model) refreshList(preferID string) {
	prevCursor := m.table.Cursor()
	tasks := m.visibleTasks()
	if m.pendingRevealID != "" && slices.ContainsFunc(tasks, func(t model.Task) bool {
		return t.ID == m.pendingRevealID
	}) {
		m.pendingRevealID = ""
	}
	m.table.SetRows(m.taskRows(tasks))
	if len(tasks) == 0 {
		m.table.SetCursor(0)
		m.selectedID = ""
		return
	}
	if preferID != "" {
		for i, t := range tasks {
			if t.ID == preferID {
				m.table.SetCursor(i)
				m.selectedID = t.ID
				return
			}
		}
	}
	cursor := prevCursor
	if cursor < 0 {
		cursor = 0
	}
	if cursor >= len(tasks) {
		cursor = len(tasks) - 1
	}
	m.table.SetCursor(cursor)
	m.selectedID = tasks[cursor].ID
}

func (m Model) currentTaskID() string {
	if _, id, ok := m.taskAtCursor(); ok {
		return id
	}
	return m.selectedID
}

func (m Model) taskVisible(id string) bool {
	for _, t := range m.visibleTasks() {
		if t.ID == id {
			return true
		}
	}
	return false
}

func (m *Model) appendListFilter(text string) {
	text = termtext.Line(text)
	if text == "" {
		return
	}
	id := m.currentTaskID()
	m.listFilter += text
	m.refreshList(id)
}

func (m *Model) backspaceListFilter() {
	if m.listFilter == "" {
		return
	}
	runes := []rune(m.listFilter)
	id := m.currentTaskID()
	m.listFilter = string(runes[:len(runes)-1])
	m.refreshList(id)
}

func (m *Model) clearListFilter() {
	id := m.currentTaskID()
	if m.pendingRevealID != "" && m.taskExists(m.pendingRevealID) {
		id = m.pendingRevealID
	}
	m.pendingRevealID = ""
	m.listFilter = ""
	m.refreshList(id)
}
