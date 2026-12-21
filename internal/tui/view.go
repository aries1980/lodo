package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/aries1980/lodo/internal/termtext"
)

func wrapLine(s string, width int) []string {
	s = termtext.Line(s)
	if width <= 0 {
		width = 80
	}
	if lipgloss.Width(s) <= width {
		return []string{s}
	}
	indent := s[:len(s)-len(strings.TrimLeft(s, " \t"))]
	body := strings.TrimLeft(s, " \t")
	words := strings.Fields(body)
	if len(words) == 0 {
		return []string{fitWidth(s, width)}
	}
	lines := make([]string, 0, len(words)/4+1)
	current := indent
	for _, word := range words {
		candidate := current
		if current != indent {
			candidate += " "
		}
		candidate += word
		if lipgloss.Width(candidate) <= width {
			current = candidate
			continue
		}
		if current != indent {
			lines = append(lines, current)
		}
		current = indent + fitWidth(word, width-lipgloss.Width(indent))
	}
	if current != "" {
		lines = append(lines, current)
	}
	return lines
}

func fitWidth(s string, width int) string {
	s = termtext.Line(s)
	if width <= 0 {
		width = 80
	}
	if lipgloss.Width(s) <= width {
		return s
	}
	if width == 1 {
		return "…"
	}
	target := width - 1
	var b strings.Builder
	used := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if used+rw > target {
			break
		}
		b.WriteRune(r)
		used += rw
	}
	return b.String() + "…"
}

func (m Model) renderFooterHint(seg string) string {
	key, desc, ok := strings.Cut(seg, ": ")
	if !ok {
		return m.st.select_.Render(seg)
	}
	return m.st.select_.Render(key) + m.st.dim.Render(": "+desc)
}

func (m Model) footerLine(segments []string) string {
	width := m.width
	if width <= 0 {
		width = 80
	}
	if len(segments) == 0 {
		return ""
	}
	segments = append([]string(nil), segments...)
	for i, seg := range segments {
		segments[i] = termtext.Line(seg)
	}
	const sepPlain = " · "
	sep := m.st.dim.Render(sepPlain)
	sepWidth := lipgloss.Width(sepPlain)
	tail := segments[len(segments)-1]
	tailRendered := m.renderFooterHint(tail)
	tailWidth := lipgloss.Width(tail)
	if tailWidth > width {
		return m.st.dim.Render(fitWidth(tail, width))
	}
	maxPrefixWidth := width - tailWidth - sepWidth
	out := ""
	outWidth := 0
	for _, seg := range segments[:len(segments)-1] {
		segWidth := lipgloss.Width(seg)
		if out == "" {
			if segWidth > maxPrefixWidth {
				break
			}
			out = m.renderFooterHint(seg)
			outWidth = segWidth
			continue
		}
		if outWidth+sepWidth+segWidth > maxPrefixWidth {
			break
		}
		out += sep + m.renderFooterHint(seg)
		outWidth += sepWidth + segWidth
	}
	if out == "" {
		return tailRendered
	}
	return out + sep + tailRendered
}

func (m Model) lineWidth() int {
	if m.width <= 0 {
		return 80
	}
	return m.width
}

func (m Model) terminalHeight() int {
	if m.height <= 0 {
		return 24
	}
	return m.height
}

func clipLines(s string, maxLines int) string {
	if maxLines <= 0 || s == "" {
		return s
	}
	lines := strings.Split(s, "\n")
	if len(lines) <= maxLines {
		return s
	}
	return strings.Join(lines[:maxLines], "\n")
}

func (m Model) statusStyle() lipgloss.Style {
	if m.statusPersistent {
		return m.st.err
	}
	return m.st.dim
}

func (m Model) statusLine() string {
	if m.status == "" {
		return ""
	}
	return m.statusStyle().Render(fitWidth(m.status, m.lineWidth()))
}

func (m Model) viewList() string {
	title := "Tasks"
	if m.listFilter != "" {
		title += fmt.Sprintf(" (%d of %d)", len(m.visibleTasks()), len(m.data.Tasks))
	}
	title += "  sort: " + m.sortMode.String()
	if m.filtering {
		title += "  filter: " + m.listFilter
	}
	width := m.lineWidth()
	help := m.footerLine([]string{
		"c: complete", "d: delete", "r: reload", "/: filter", "s: sort", "q: quit", "enter", "e: edit", "n: new", "?: help",
	})
	tableBody := m.table.View()
	if len(m.visibleTasks()) == 0 {
		empty := "No tasks loaded."
		if m.listFilter != "" {
			empty = "No tasks match the current filter."
		}
		tableBody = m.st.dim.Render(fitWidth(empty, width))
	}
	s := m.st.title.Render(fitWidth(title, width)) + "\n" + tableBody + "\n" + help
	if line := m.statusLine(); line != "" {
		s += "\n" + line
	}
	if len(m.data.Issues) > 0 {
		s += "\n" + m.st.dim.Render(fitWidth(fmt.Sprintf("graph issues: %d (see lodo check)", len(m.data.Issues)), width))
	}
	return s
}

func (m Model) viewTask() string {
	width := m.lineWidth()
	header := "Task"
	page, graph := "—", "—"
	if t, ok := m.taskByID(m.selectedID); ok {
		header = "Task: " + t.Text
		if page == "—" && m.data.PageOf[m.selectedID] != "" {
			page = m.data.PageOf[m.selectedID]
		}
		if t.Graph != "" {
			graph = t.Graph
		} else if g := m.data.GraphOf[m.selectedID]; g != "" {
			graph = g
		}
	}
	if page == "—" {
		if p := m.data.PageOf[m.selectedID]; p != "" {
			page = p
		}
	}
	if graph == "—" {
		if g := m.data.GraphOf[m.selectedID]; g != "" {
			graph = g
		}
	}
	var sb strings.Builder
	sb.WriteString(m.st.title.Render(fitWidth(header, width)) + "\n")
	sb.WriteString(m.st.dim.Render(fitWidth(fmt.Sprintf("page: %s  graph: %s", page, graph), width)) + "\n")
	sb.WriteString(m.viewport.View() + "\n")
	sb.WriteString(m.resolvedFooter())
	if line := m.statusLine(); line != "" {
		sb.WriteString(line + "\n")
	}
	sb.WriteString(m.footerLine([]string{"esc/q: back to list", "e: edit", "c: complete", "d: delete", "r: reload", "n: new", "?: help"}))
	return sb.String()
}

func (m Model) resolvedFooter() string {
	footer := footerFor(m.selectedID, &m.data)
	if footer == "" {
		return ""
	}
	var sb strings.Builder
	for line := range strings.SplitSeq(strings.TrimSpace(footer), "\n") {
		if line == "" {
			continue
		}
		sb.WriteString(fitWidth(line, m.lineWidth()) + "\n")
	}
	return sb.String()
}

func (m Model) breadcrumbLine() string {
	crumb := m.newTaskBreadcrumb()
	if crumb == "" {
		return ""
	}
	return m.st.dim.Render(fitWidth(crumb, m.lineWidth())) + "\n"
}

func (m Model) pickerBreadcrumb() string {
	switch m.state {
	case statePickSource:
		source := "…"
		if entry, ok := m.picker.selectedEntry(); ok && !entry.create {
			source = entry.label
		}
		return "New task -> " + source + " / …"
	case statePickPage:
		sourceName := m.newSource
		if m.changingDestination && m.pendingSource != "" {
			sourceName = m.pendingSource
		}
		source := m.destinationSourceLabel(sourceName)
		page := "…"
		if entry, ok := m.picker.selectedEntry(); ok {
			if entry.create {
				if q := strings.TrimSpace(m.picker.query); q != "" {
					page = q
				}
			} else {
				page = entry.label
			}
		}
		return "New task -> " + source + " / " + page
	default:
		return m.newTaskBreadcrumb()
	}
}

func (m Model) failureHelp(hints string) string {
	segments := strings.Split(hints, "  ")
	segments = append(segments, "q: quit", "?: help")
	return m.footerLine(segments)
}

func (m Model) viewInvalid() string {
	hints := validationHints(m.issues)
	if m.creating {
		hints += "  d: change destination"
	}
	return m.breadcrumbLine() + m.st.err.Render(fitWidth("Validation failed — save blocked", m.lineWidth())) + "\n" +
		m.viewport.View() + "\n" + m.failureHelp(hints)
}

func (m Model) viewDuplicateConfirm() string {
	return m.breadcrumbLine() + m.st.err.Render(fitWidth("Duplicate task text — confirm save", m.lineWidth())) + "\n" +
		m.st.dim.Render(fitWidth("Warning: "+m.duplicateWarning, m.lineWidth())) + "\n" +
		m.viewport.View() + "\n" + m.failureHelp("y: save anyway  d: change destination  e: re-edit  esc: discard")
}

func (m Model) viewEditorFailed() string {
	detail := ""
	if m.status != "" {
		detail = fitWidth(m.status, m.lineWidth()) + "\n"
	}
	return m.breadcrumbLine() + m.st.err.Render(fitWidth("Editor failed", m.lineWidth())) + "\n" + detail +
		m.viewport.View() + "\n" + m.failureHelp(editorHints())
}

func (m Model) viewSaveFailed() string {
	detail := ""
	if m.status != "" {
		detail = fitWidth(m.status, m.lineWidth()) + "\n"
	}
	return m.breadcrumbLine() + m.st.err.Render(fitWidth("Save failed", m.lineWidth())) + "\n" + detail +
		m.viewport.View() + "\n" + m.failureHelp(saveHints())
}

func (m Model) viewSavePartial() string {
	rec := m.recovery
	if rec == nil {
		return m.viewSaveFailed()
	}
	width := m.lineWidth()
	title := rec.title()
	detail := ""
	if m.status != "" && m.status != title {
		detail = fitWidth(m.status, width) + "\n"
	} else if rec.err != nil {
		detail = fitWidth(rec.err.Error(), width) + "\n"
	}
	idLine := ""
	if rec.id != "" {
		idLine = m.st.dim.Render(fitWidth("block: "+rec.id, width)) + "\n"
	}
	hints := "r: reload  esc: dismiss"
	if m.canRepairRecovery() {
		hints = "s/ctrl+s: repair " + rec.step + "  " + hints
	}
	body := Highlight(rec.content, m.th)
	return m.st.err.Render(fitWidth(title, width)) + "\n" + detail + idLine + body + "\n" + m.failureHelp(hints)
}

func (m Model) viewSaveUncertain() string {
	width := m.lineWidth()
	detail := ""
	if m.status != "" {
		detail = fitWidth(m.status, width) + "\n"
	}
	draft := ""
	if m.editedContent != "" {
		draft = Highlight(m.editedContent, m.th) + "\n"
	}
	return m.st.err.Render(fitWidth("Save outcome unknown", width)) + "\n" + detail + draft +
		m.failureHelp("r: reload/inspect  esc: discard draft")
}

func (m Model) completeWarningLines() []string {
	if len(m.actionDescendants) == 0 {
		return nil
	}
	lines := []string{fmt.Sprintf("Warning: completing this container hides pending descendants (%d):", len(m.actionDescendants))}
	shown := m.actionDescendants
	if len(shown) > 3 {
		shown = shown[:3]
	}
	for _, title := range shown {
		lines = append(lines, "  - "+title)
	}
	if remaining := len(m.actionDescendants) - len(shown); remaining > 0 {
		lines = append(lines, fmt.Sprintf("  +%d more", remaining))
	}
	for i, line := range lines {
		lines[i] = termtext.Line(line)
	}
	return lines
}

func (m Model) conflictBody() string {
	var sb strings.Builder
	for i, line := range m.completeWarningLines() {
		if m.conflictAction == actionComplete {
			if i == 0 {
				sb.WriteString(m.st.err.Render(line) + "\n")
			} else {
				sb.WriteString(m.st.dim.Render(line) + "\n")
			}
		}
	}
	if m.conflictAction == actionDelete && !m.conflictMissing {
		if m.conflictSubtreeChanged {
			sb.WriteString(m.st.err.Render("Affected subtree changed since the delete prompt.") + "\n")
		}
		if m.deleteScope.ID != "" {
			for _, line := range m.deleteScopeLines(m.deleteScope) {
				style := m.st.dim
				if strings.HasPrefix(line, "Affected descendants: unknown") ||
					strings.HasPrefix(line, "Broken references") ||
					strings.HasPrefix(line, "Affected subtree changed") {
					style = m.st.err
				}
				sb.WriteString(style.Render(line) + "\n")
			}
		}
	}
	switch m.conflictAction {
	case actionDelete:
		if !m.conflictMissing {
			sb.WriteString(m.st.dim.Render("Remote:") + "\n")
			sb.WriteString(Highlight(m.conflictRemote, m.th))
		}
	case actionComplete:
		if m.actionContent != "" {
			sb.WriteString(m.st.dim.Render("Draft:") + "\n")
			sb.WriteString(Highlight(m.actionContent, m.th))
		}
		if !m.conflictMissing {
			if m.actionContent != "" {
				sb.WriteString("\n")
			}
			sb.WriteString(m.st.dim.Render("Remote:") + "\n")
			sb.WriteString(Highlight(m.conflictRemote, m.th))
		}
	default:
		sb.WriteString(m.st.dim.Render("Draft:") + "\n")
		sb.WriteString(Highlight(m.editedContent, m.th))
		if !m.conflictMissing {
			sb.WriteString("\n" + m.st.dim.Render("Remote:") + "\n")
			sb.WriteString(Highlight(m.conflictRemote, m.th))
		}
	}
	if !m.conflictMissing && m.conflictHasVersion {
		if notes := conflictVersionNotes(m.conflictLoadedVersion, m.conflictRemoteVersion); len(notes) > 0 {
			sb.WriteString("\n" + m.st.dim.Render(termtext.Line("Remote details: "+strings.Join(notes, "; "))))
		}
	}
	return strings.TrimRight(sb.String(), "\n")
}

func (m *Model) syncConflictViewport() {
	m.conflictViewport.SetContent(m.conflictBody())
}

func (m *Model) prepareConflictViewport() {
	m.syncConflictViewport()
	m.conflictViewport.GotoTop()
}

func (m Model) viewConflict() string {
	m.resizeOverlays()
	m.syncConflictViewport()
	width := m.lineWidth()
	title := "Remote content changed — save blocked"
	hints := "o: overwrite with draft  r: reload/discard  e: re-edit  esc: discard"
	if m.conflictMissing {
		hints = "r: reload/discard  e: re-edit  esc: discard"
	}
	switch m.conflictAction {
	case actionComplete:
		title = "Remote content changed — complete blocked"
		hints = "r: reload/discard  esc: cancel"
		if m.conflictOverwriteAllowed() {
			hints = "o: complete anyway  " + hints
		}
	case actionDelete:
		title = "Remote content changed — delete blocked"
		hints = "r: reload/discard  esc: cancel"
		if m.conflictOverwriteAllowed() {
			hints = "o: delete anyway  " + hints
		}
	}
	if m.conflictMissing && m.conflictAction != actionNone {
		hints = "r: reload/discard  esc: cancel"
	}
	var sb strings.Builder
	sb.WriteString(m.st.err.Render(fitWidth(title, width)) + "\n")
	if m.conflictMissing {
		sb.WriteString(fitWidth("The task block no longer exists in its backend.", width) + "\n")
	} else {
		sb.WriteString(fitWidth("The task block was changed by another writer since the TUI loaded it.", width) + "\n")
	}
	sb.WriteString(m.conflictViewport.View() + "\n")
	sb.WriteString(m.failureHelp(hints))
	return clipLines(sb.String(), m.terminalHeight())
}

func (m Model) viewSaving() string {
	return m.st.dim.Render(fitWidth(m.spinner.View()+" "+m.status, m.lineWidth()))
}

func (m Model) viewReloadFailed() string {
	title := m.reloadAction.reloadFailureTitle()
	hints := "r: retry reload"
	if m.recovery != nil {
		hints = "r: retry reload  esc: dismiss"
		switch m.recovery.outcome {
		case saveOutcomePartial:
			if m.recovery.repaired {
				if m.recovery.created {
					title = "Task created; status synced, but reload failed"
				} else {
					title = "Task updated; status synced, but reload failed"
				}
			} else {
				title = m.recovery.title() + " — reload failed"
			}
		default:
			title = "Save outcome unknown — reload failed"
		}
	}
	return m.st.err.Render(fitWidth(title, m.lineWidth())) + "\n" +
		m.st.dim.Render(fitWidth(m.status, m.lineWidth())) + "\n" +
		m.failureHelp(hints)
}

func (m Model) viewCompleteConfirm() string {
	width := m.lineWidth()
	var sb strings.Builder
	sb.WriteString(m.st.err.Render(fitWidth("Complete task — confirmation", width)) + "\n")
	sb.WriteString(fitWidth(fmt.Sprintf("Complete %q?", m.actionText), width) + "\n")
	detail := "This marks the block DONE and removes it from the Task list."
	if page := m.data.PageOf[m.selectedID]; page != "" {
		detail = fmt.Sprintf("Page: %s  %s", page, detail)
	}
	sb.WriteString(m.st.dim.Render(fitWidth(detail, width)) + "\n")
	for i, line := range m.completeWarningLines() {
		if i == 0 {
			sb.WriteString(m.st.err.Render(fitWidth(line, width)) + "\n")
		} else {
			sb.WriteString(m.st.dim.Render(fitWidth(line, width)) + "\n")
		}
	}
	sb.WriteString(m.failureHelp("y: complete  esc/n: cancel"))
	return sb.String()
}

func (m Model) viewDeleteConfirm() string {
	width := m.lineWidth()
	scope := m.deleteScope
	title := m.deleteText
	if title == "" {
		title = scope.Title
	}
	source := scope.Source
	if source == "" {
		graphName := m.data.GraphOf[m.deleteID]
		if src, ok := findSource(m.data, graphName); ok {
			source = sourceLabel(src)
		} else if strings.TrimSpace(graphName) != "" {
			source = graphName
		} else {
			source = "default"
		}
	}
	page := scope.Page
	if page == "" {
		page = m.data.PageOf[m.deleteID]
	}
	if page == "" {
		page = "—"
	}
	var sb strings.Builder
	sb.WriteString(m.st.err.Render(fitWidth("Delete task — confirmation", width)) + "\n")
	sb.WriteString(fitWidth(fmt.Sprintf("Delete %q?", title), width) + "\n")
	sb.WriteString(m.st.dim.Render(fitWidth(fmt.Sprintf("Source: %s  Page: %s", source, page), width)) + "\n")
	sb.WriteString(m.st.dim.Render(fitWidth("This removes the block and every affected descendant from its backend.", width)) + "\n")
	for _, line := range m.deleteScopeLines(scope) {
		style := m.st.dim
		if strings.HasPrefix(line, "Affected descendants: unknown") || strings.HasPrefix(line, "Broken references") {
			style = m.st.err
		}
		for _, wrapped := range wrapLine(line, width) {
			sb.WriteString(style.Render(wrapped) + "\n")
		}
	}
	sb.WriteString(m.failureHelp("y: delete  esc/n: cancel"))
	return sb.String()
}

func (m Model) helpContent() (string, []string) {
	title := "Help"
	lines := []string{
		"?: close this help",
		"esc: close help",
		"ctrl+c: quit",
	}
	switch m.state {
	case stateList:
		title = "Help — Tasks"
		lines = append(lines,
			"enter: view selected task",
			"e: edit in $EDITOR",
			"c: complete task",
			"d: delete task",
			"n: new task",
			"r: reload",
			"/: filter (esc clears)",
			"s: cycle sort mode",
			"up/down/j/k: move",
			"home/end/g/G: first/last",
			"pgup/pgdn: page",
			"q: quit",
			"?: help",
		)
	case stateView:
		title = "Help — Task view"
		lines = append(lines,
			"esc/q: back to list",
			"e: edit in $EDITOR",
			"c: complete task",
			"d: delete task",
			"n: new task",
			"r: reload",
			"up/down/j/k: scroll",
			"pgup/pgdn: page",
			"?: help",
		)
	case statePickSource, statePickPage, stateFixMap:
		title = "Help — Picker"
		enterAction := "enter: select/apply"
		if m.changingDestination && m.state == statePickPage {
			enterAction = "Enter: use and save"
		}
		lines = append(lines,
			"type: filter options",
			"backspace: edit filter",
			"esc: clear filter, then back",
			"up/down/j/k: move",
			"home/end/g/G: first/last",
			"pgup/pgdn: page",
			enterAction,
			"?: help",
			"q: quit",
		)
	case stateInvalid:
		title = "Help — Validation failed"
		lines = append(lines,
			"e: re-edit in $EDITOR",
			"t: fix time-map (when offered)",
			"d: change destination (new task)",
			"esc: discard",
			"?: help",
			"q/ctrl+c: quit",
		)
	case stateEditorFailed:
		title = "Help — Editor failed"
		lines = append(lines,
			"e: re-edit in $EDITOR",
			"esc: discard",
			"?: help",
			"q/ctrl+c: quit",
		)
	case stateSaveFailed:
		title = "Help — Save failed"
		lines = append(lines,
			"s/ctrl+s: retry save",
			"e: re-edit in $EDITOR",
			"esc: discard",
			"?: help",
			"q/ctrl+c: quit",
		)
	case stateSavePartial:
		title = "Help — Partial save"
		if m.canRepairRecovery() {
			lines = append(lines, "s/ctrl+s: repair "+m.recovery.step+" by block ID")
		}
		lines = append(lines,
			"r: reload",
			"esc: dismiss",
			"?: help",
			"q/ctrl+c: quit",
		)
	case stateSaveUncertain:
		title = "Help — Save outcome unknown"
		lines = append(lines,
			"r: reload and inspect before any new save",
			"esc: discard draft",
			"?: help",
			"q/ctrl+c: quit",
		)
	case stateDuplicateConfirm:
		title = "Help — Duplicate task text"
		lines = append(lines,
			"y: save anyway",
			"d: change destination",
			"e: re-edit in $EDITOR",
			"esc: discard",
			"?: help",
			"q/ctrl+c: quit",
		)
	case stateCompleteConfirm:
		title = "Help — Complete task"
		if len(m.actionDescendants) > 0 {
			lines = append(lines, "warning: completing this container hides pending descendants")
		}
		lines = append(lines,
			"y: complete task",
			"esc/n: cancel",
			"?: help",
			"q/ctrl+c: quit",
		)
	case stateDeleteConfirm:
		title = "Help — Delete task"
		lines = append(lines,
			"delete removes the block and all affected descendants",
		)
		if m.deleteScope.UnknownImpact {
			lines = append(lines, "warning: affected descendant count is unknown")
		}
		if len(m.deleteScope.BrokenRefs) > 0 {
			lines = append(lines, "warning: deletion breaks references shown in the confirmation")
		}
		lines = append(lines,
			"y: delete task",
			"esc/n: cancel",
			"?: help",
			"q/ctrl+c: quit",
		)
	case stateConflict:
		title = "Help — Remote content changed"
		switch m.conflictAction {
		case actionComplete:
			if m.conflictOverwriteAllowed() {
				lines = append(lines, "o: complete anyway")
			}
			lines = append(lines,
				"r: reload/discard",
				"esc: cancel",
				"up/down/j/k: scroll",
				"pgup/pgdn: page",
				"?: help",
				"q/ctrl+c: quit",
			)
		case actionDelete:
			if m.conflictOverwriteAllowed() {
				lines = append(lines, "o: delete anyway")
			}
			lines = append(lines,
				"r: reload/discard",
				"esc: cancel",
				"up/down/j/k: scroll",
				"pgup/pgdn: page",
				"?: help",
				"q/ctrl+c: quit",
			)
		default:
			if m.conflictOverwriteAllowed() {
				lines = append(lines, "o: overwrite with draft")
			}
			lines = append(lines,
				"r: reload/discard",
				"e: re-edit in $EDITOR",
				"esc: discard",
				"up/down/j/k: scroll",
				"pgup/pgdn: page",
				"?: help",
				"q/ctrl+c: quit",
			)
		}
	case stateReloadFailed:
		title = "Help — Reload failed"
		lines = append(lines, "r: retry reload")
		if m.recovery != nil {
			lines = append(lines, "esc: dismiss")
		}
		lines = append(lines,
			"?: help",
			"q/ctrl+c: quit",
		)
	case stateSaving:
		title = "Help — Working"
		lines = append(lines, "ctrl+c: quit", "?: help")
	}
	return title, lines
}

func (m Model) helpBody() string {
	_, lines := m.helpContent()
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		out = append(out, "  "+termtext.Line(line))
	}
	return strings.Join(out, "\n")
}

func (m Model) viewHelp() string {
	title, _ := m.helpContent()
	m.resizeOverlays()
	width := m.lineWidth()
	m.helpViewport.SetContent(m.helpBody())
	var sb strings.Builder
	sb.WriteString(m.st.title.Render(fitWidth(title, width)) + "\n")
	sb.WriteString(m.helpViewport.View() + "\n")
	sb.WriteString(m.footerLine([]string{"j/k: scroll", "esc: close", "?: close"}))
	return clipLines(sb.String(), m.terminalHeight())
}
