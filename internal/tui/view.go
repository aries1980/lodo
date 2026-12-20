package tui

import (
	"fmt"
	"strings"
)

func (m Model) viewList() string {
	help := m.st.dim.Render("enter: view  e: edit in $EDITOR  n: new  q: quit   tasks: " + fmt.Sprint(len(m.data.Tasks)))
	s := m.st.title.Render("Tasks") + "\n" + m.table.View() + "\n" + help
	if m.status != "" {
		s += "\n" + m.st.dim.Render(m.status)
	}
	if len(m.data.Issues) > 0 {
		s += "\n" + m.st.dim.Render(fmt.Sprintf("graph issues: %d (see lodo check)", len(m.data.Issues)))
	}
	return s
}

func (m Model) viewTask() string {
	help := m.st.dim.Render("esc: back  e: edit  q: quit")
	return m.st.title.Render("Task") + "\n" + m.viewport.View() + "\n" + help
}

func (m Model) viewInvalid() string {
	help := m.st.dim.Render("e: re-edit  t: fix time-map  esc: discard  q: quit")
	title := m.status
	if title == "" {
		title = "Validation blocked save"
	}
	return m.st.err.Render(title) + "\n" + m.viewport.View() + "\n" + help
}

func (m Model) viewSaving() string {
	return m.st.dim.Render(m.status)
}

func (m Model) viewReloadFailed() string {
	return m.st.err.Render("Save completed, but reload failed") + "\n" +
		m.st.dim.Render(m.status) + "\n" +
		m.st.dim.Render("r: retry reload  q: quit")
}

func (m Model) viewNewPageName() string {
	var sb strings.Builder
	sb.WriteString(m.st.title.Render("New task list") + "\n")
	sb.WriteString(m.pageField.View() + "\n")
	if m.status != "" {
		sb.WriteString(m.st.err.Render(m.status) + "\n")
	}
	sb.WriteString(m.st.dim.Render("enter: create  esc: back"))
	return sb.String()
}
