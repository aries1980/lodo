package tui

import (
	"fmt"
	"strings"
)

func (m Model) viewList() string {
	title := "Tasks"
	if m.listFilter != "" {
		title += fmt.Sprintf(" (%d of %d)", len(m.visibleTasks()), len(m.data.Tasks))
	}
	title += "  sort: " + m.sortMode.String()
	if m.filtering {
		title += "  filter: " + m.listFilter
	}
	help := m.st.dim.Render("enter: view  e: edit in $EDITOR  n: new  r: reload  /: filter  s: sort  q: quit")
	tableBody := m.table.View()
	if len(m.visibleTasks()) == 0 {
		empty := "No tasks loaded."
		if m.listFilter != "" {
			empty = "No tasks match the current filter."
		}
		tableBody = m.st.dim.Render(empty)
	}
	s := m.st.title.Render(title) + "\n" + tableBody + "\n" + help
	if m.status != "" {
		s += "\n" + m.st.dim.Render(m.status)
	}
	if len(m.data.Issues) > 0 {
		s += "\n" + m.st.dim.Render(fmt.Sprintf("graph issues: %d (see lodo check)", len(m.data.Issues)))
	}
	return s
}

func (m Model) viewTask() string {
	help := m.st.dim.Render("esc: back  e: edit  r: reload  q: quit")
	return m.st.title.Render("Task") + "\n" + m.viewport.View() + "\n" + help
}

func (m Model) breadcrumbLine() string {
	crumb := m.newTaskBreadcrumb()
	if crumb == "" {
		return ""
	}
	return m.st.dim.Render(crumb) + "\n"
}

func (m Model) pickerBreadcrumb() string {
	switch m.state {
	case statePickSource:
		source := "…"
		if m.picker.cursor >= 0 && m.picker.cursor < len(m.picker.options) {
			source = m.picker.options[m.picker.cursor]
		}
		return "New task -> " + source + " / …"
	case statePickPage:
		source := m.destinationSourceLabel(m.newSource)
		page := "…"
		if val, ok := m.picker.selectedValue(); ok {
			if val == newPageMarker {
				if q := strings.TrimSpace(m.picker.query); q != "" {
					page = q
				}
			} else {
				page = val
			}
		}
		return "New task -> " + source + " / " + page
	default:
		return m.newTaskBreadcrumb()
	}
}

func (m Model) viewInvalid() string {
	hints := validationHints(m.issues)
	if m.creating {
		hints += "  d: change destination"
	}
	help := m.st.dim.Render(hints + "  q: quit")
	return m.breadcrumbLine() + m.st.err.Render("Validation failed — save blocked") + "\n" + m.viewport.View() + "\n" + help
}

func (m Model) viewDuplicateConfirm() string {
	help := m.st.dim.Render("y: save anyway  d: change destination  e: re-edit  esc: discard  q: quit")
	return m.breadcrumbLine() + m.st.err.Render("Duplicate task text — confirm save") + "\n" +
		m.st.dim.Render("Warning: "+m.duplicateWarning) + "\n" +
		m.viewport.View() + "\n" + help
}

func (m Model) viewEditorFailed() string {
	detail := ""
	if m.status != "" {
		detail = m.status + "\n"
	}
	help := m.st.dim.Render(editorHints() + "  q: quit")
	return m.breadcrumbLine() + m.st.err.Render("Editor failed") + "\n" + detail + m.viewport.View() + "\n" + help
}

func (m Model) viewSaveFailed() string {
	detail := ""
	if m.status != "" {
		detail = m.status + "\n"
	}
	help := m.st.dim.Render(saveHints() + "  q: quit")
	return m.breadcrumbLine() + m.st.err.Render("Save failed") + "\n" + detail + m.viewport.View() + "\n" + help
}

func (m Model) viewConflict() string {
	title := m.st.err.Render("Remote content changed — save blocked")
	var sb strings.Builder
	sb.WriteString(title + "\n")
	if m.conflictMissing {
		sb.WriteString("The task block no longer exists in its backend.\n")
	} else {
		sb.WriteString("The task block was changed by another writer since the TUI loaded it.\n")
	}
	sb.WriteString(m.st.dim.Render("Draft:") + "\n")
	sb.WriteString(Highlight(m.editedContent, m.th) + "\n")
	if !m.conflictMissing {
		sb.WriteString(m.st.dim.Render("Remote:") + "\n")
		sb.WriteString(Highlight(m.conflictRemote, m.th) + "\n")
	}
	sb.WriteString(m.st.dim.Render("o: overwrite with draft  r: reload/discard  e: re-edit  esc: discard  q: quit"))
	return sb.String()
}

func (m Model) viewSaving() string {
	return m.st.dim.Render(m.spinner.View() + " " + m.status)
}

func (m Model) viewReloadFailed() string {
	return m.st.err.Render("Save completed, but reload failed") + "\n" +
		m.st.dim.Render(m.status) + "\n" +
		m.st.dim.Render("r: retry reload  q: quit")
}
