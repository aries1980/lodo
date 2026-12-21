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
	if lipgloss.Width(indent) >= width {
		indent = ""
	}
	avail := width - lipgloss.Width(indent)
	if avail < 1 {
		avail = width
		indent = ""
	}
	words := strings.Fields(body)
	if len(words) == 0 {
		return splitWidth(s, width)
	}
	lines := make([]string, 0, len(words)/4+1)
	current := ""
	flush := func() {
		if current != "" {
			lines = append(lines, indent+current)
			current = ""
		}
	}
	for _, word := range words {
		if lipgloss.Width(word) > avail {
			flush()
			chunks := splitWidth(word, avail)
			for i, chunk := range chunks {
				if i < len(chunks)-1 {
					lines = append(lines, indent+chunk)
				} else {
					current = chunk
				}
			}
			continue
		}
		if current == "" {
			current = word
			continue
		}
		if lipgloss.Width(current)+1+lipgloss.Width(word) <= avail {
			current += " " + word
			continue
		}
		flush()
		current = word
	}
	flush()
	if len(lines) == 0 {
		return []string{""}
	}
	return lines
}

func splitWidth(s string, width int) []string {
	if width <= 0 {
		width = 1
	}
	if lipgloss.Width(s) <= width {
		return []string{s}
	}
	chunks := make([]string, 0, lipgloss.Width(s)/width+1)
	for s != "" {
		if lipgloss.Width(s) <= width {
			chunks = append(chunks, s)
			break
		}
		prefix := truncateCells(s, width)
		if prefix == "" {
			break
		}
		chunks = append(chunks, prefix)
		s = strings.TrimPrefix(s, prefix)
	}
	if len(chunks) == 0 {
		return []string{""}
	}
	return chunks
}

func truncateCells(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= width {
		return s
	}
	return lipgloss.NewStyle().MaxWidth(width).Inline(true).Render(s)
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
	return truncateCells(s, width-1) + "…"
}

func (m Model) renderFooterHint(seg string) string {
	key, desc, ok := strings.Cut(seg, ": ")
	if !ok {
		return m.st.select_.Render(seg)
	}
	return m.st.select_.Render(key) + m.st.dim.Render(": "+desc)
}

func (m Model) footerLine(segments []string) string {
	width := m.lineWidth()
	if len(segments) == 0 {
		return ""
	}
	segments = append([]string(nil), segments...)
	for i, seg := range segments {
		segments[i] = termtext.Line(seg)
	}
	const sepPlain = "  "
	sep := m.st.dim.Render(sepPlain)
	sepWidth := lipgloss.Width(sep)
	tail := segments[len(segments)-1]
	tailRendered := m.renderFooterHint(tail)
	tailWidth := lipgloss.Width(tailRendered)
	if tailWidth > width {
		return m.st.dim.Render(fitWidth(tail, width))
	}
	maxPrefixWidth := width - tailWidth - sepWidth
	out := ""
	outWidth := 0
	for _, seg := range segments[:len(segments)-1] {
		rendered := m.renderFooterHint(seg)
		segWidth := lipgloss.Width(rendered)
		if out == "" {
			if segWidth > maxPrefixWidth {
				continue
			}
			out = rendered
			outWidth = segWidth
			continue
		}
		if outWidth+sepWidth+segWidth > maxPrefixWidth {
			continue
		}
		out += sep + rendered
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

func clampViewHeight(view string, height int) string {
	if height <= 0 || view == "" {
		return view
	}
	lines := strings.Split(view, "\n")
	if len(lines) <= height {
		return view
	}
	if height == 1 {
		return lines[len(lines)-1]
	}
	out := make([]string, 0, height)
	out = append(out, lines[:height-1]...)
	out = append(out, lines[len(lines)-1])
	return strings.Join(out, "\n")
}

func textLineCount(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

func appendWrappedLines(dst []string, style lipgloss.Style, text string, width int) []string {
	if text == "" {
		return dst
	}
	for _, line := range wrapLine(text, width) {
		dst = append(dst, style.Render(line))
	}
	return dst
}

func (m Model) viewportBudget(prefixLines, suffixLines int) (int, bool) {
	avail := m.terminalHeight() - prefixLines - suffixLines
	return avail, avail >= 1
}

func (m Model) resizePromptView(detail, cancel string) string {
	width := m.lineWidth()
	height := m.terminalHeight()
	lines := appendWrappedLines(nil, m.st.title, "Resize terminal", width)
	if detail != "" {
		lines = appendWrappedLines(lines, m.st.dim, detail, width)
	}
	if cancel != "" {
		lines = appendWrappedLines(lines, m.st.dim, cancel, width)
	}
	return clampRenderedLines(lines, height)
}

func clampRenderedLines(lines []string, max int) string {
	if max <= 0 {
		return ""
	}
	if len(lines) > max {
		if max == 1 {
			lines = lines[len(lines)-1:]
		} else {
			out := append([]string{}, lines[:max-1]...)
			out = append(out, lines[len(lines)-1])
			lines = out
		}
	}
	return strings.Join(lines, "\n")
}

func joinRendered(prefix, body, suffix []string) string {
	lines := make([]string, 0, len(prefix)+len(body)+len(suffix))
	lines = append(lines, prefix...)
	lines = append(lines, body...)
	lines = append(lines, suffix...)
	return strings.Join(lines, "\n")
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

type headerPiece struct {
	rendered string
	width    int
}

func styledHeaderPiece(text string, style lipgloss.Style) headerPiece {
	rendered := style.Render(text)
	return headerPiece{rendered: rendered, width: lipgloss.Width(rendered)}
}

func (m Model) listHeader() string {
	width := m.lineWidth()
	st := m.st
	hasIssues := len(m.data.Issues) > 0
	issueRendered := ""
	issueWidth := 0
	if hasIssues {
		label := "i"
		count := countLabel(len(m.data.Issues), "issue", "issues")
		issueRendered = st.select_.Render(label) + st.dim.Render(" "+count)
		issueWidth = lipgloss.Width(issueRendered)
	}
	query := ""
	if m.filtering || m.listFilter != "" {
		query = "/" + termtext.Line(m.listFilter)
	}
	countWide, countCompact := "", ""
	if m.listFilter != "" {
		countWide = fmt.Sprintf("%d of %d", len(m.visibleTasks()), len(m.data.Tasks))
		countCompact = fmt.Sprintf("%d/%d", len(m.visibleTasks()), len(m.data.Tasks))
	}
	title := styledHeaderPiece("Tasks", st.title)
	sortWide := "sort: " + m.sortMode.String()
	sortCompact := "by " + m.sortMode.short()

	build := func(count, queryText, sortText string) []headerPiece {
		pieces := []headerPiece{title}
		if count != "" {
			pieces = append(pieces, styledHeaderPiece(count, st.dim))
		}
		if queryText != "" {
			pieces = append(pieces, styledHeaderPiece(queryText, st.select_))
		}
		if sortText != "" {
			pieces = append(pieces, styledHeaderPiece(sortText, st.dim))
		}
		return pieces
	}
	widthOf := func(pieces []headerPiece, gap int) int {
		total := 0
		for i, piece := range pieces {
			if i > 0 {
				total += gap
			}
			total += piece.width
		}
		if hasIssues {
			total += gap + issueWidth
		}
		return total
	}
	fits := func(pieces []headerPiece, gap int) bool {
		return widthOf(pieces, gap) <= width
	}
	candidates := make([][]headerPiece, 0, 4)
	if width >= 60 {
		candidates = append(candidates, build(countWide, query, sortWide))
	}
	candidates = append(candidates,
		build(countCompact, query, sortCompact),
		build(countCompact, query, ""),
		build("", query, ""),
	)
	gap := 2
	var pieces []headerPiece
	for _, candidate := range candidates {
		if fits(candidate, gap) {
			pieces = candidate
			break
		}
	}
	if pieces == nil {
		gap = 1
		for _, candidate := range candidates {
			if fits(candidate, gap) {
				pieces = candidate
				break
			}
		}
	}
	if pieces == nil {
		pieces = []headerPiece{title}
		if query != "" {
			available := width - title.width - gap
			if hasIssues {
				available -= gap + issueWidth
			}
			if available >= 1 {
				pieces = append(pieces, styledHeaderPiece(fitWidth(query, available), st.select_))
			}
		}
		if hasIssues && widthOf(pieces, gap) > width {
			pieces = []headerPiece{title}
		}
	}
	left := pieces[0].rendered
	leftWidth := pieces[0].width
	for _, piece := range pieces[1:] {
		left += strings.Repeat(" ", gap) + piece.rendered
		leftWidth += gap + piece.width
	}
	if hasIssues {
		space := width - leftWidth - issueWidth
		if space < gap {
			space = gap
		}
		if leftWidth+space+issueWidth > width {
			space = width - leftWidth - issueWidth
			if space < 1 {
				return st.title.Render(fitWidth("Tasks", width))
			}
		}
		return left + strings.Repeat(" ", space) + issueRendered
	}
	return left
}

func (m Model) emptyListText() string {
	if m.listFilter != "" {
		return "No tasks match the current filter.  Esc: clear filter"
	}
	text := "No tasks loaded."
	hints := make([]string, 0, 2)
	if len(writableTaskSources(m.data)) > 0 {
		hints = append(hints, "n: new task")
	}
	if len(m.data.Issues) > 0 {
		hints = append(hints, fmt.Sprintf("i: %s", countLabel(len(m.data.Issues), "issue", "issues")))
	}
	if len(hints) > 0 {
		text += "  " + strings.Join(hints, "  ")
	}
	return text
}

func (m Model) viewList() string {
	width := m.lineWidth()
	height := m.terminalHeight()
	if !m.listCanFit() {
		return m.resizePromptView(fmt.Sprintf("Need at least 5 rows; have %d", height), "q: quit")
	}
	m.syncTableHeight()
	tableBody := m.table.View()
	if len(m.visibleTasks()) == 0 {
		tableBody = m.st.dim.Render(fitWidth(m.emptyListText(), width))
	}
	var sb strings.Builder
	sb.WriteString(m.listHeader() + "\n")
	sb.WriteString(tableBody + "\n")
	if line := m.statusLine(); line != "" {
		sb.WriteString(line + "\n")
	}
	sb.WriteString(m.actionsFooter())
	return sb.String()
}

func (m Model) issuesBody() string {
	width := m.lineWidth()
	var sb strings.Builder
	for i, is := range m.data.Issues {
		if i > 0 {
			sb.WriteByte('\n')
		}
		for _, line := range wrapLine(fmt.Sprintf("%d. %s", i+1, termtext.Line(is.Kind)), width) {
			sb.WriteString(line + "\n")
		}
		if context := termtext.Line(is.Context); context != "" {
			for _, line := range wrapLine("   "+context, width) {
				sb.WriteString(line + "\n")
			}
		}
		if detail := termtext.Line(is.Detail); detail != "" {
			for _, line := range wrapLine("   "+detail, width) {
				sb.WriteString(line + "\n")
			}
		}
	}
	return strings.TrimRight(sb.String(), "\n")
}

func (m Model) issuesViewportHeight() int {
	return m.terminalHeight() - 2
}

func (m Model) viewIssues() string {
	width := m.lineWidth()
	m.resizeOverlays()
	title := fmt.Sprintf("Issues  %s", countLabel(len(m.data.Issues), "issue", "issues"))
	prefix := []string{m.st.title.Render(fitWidth(title, width))}
	suffix := []string{m.actionsFooter()}
	height, ok := m.viewportBudget(len(prefix), len(suffix))
	if !ok {
		return m.resizePromptView(fmt.Sprintf("Need 3 rows; have %d", m.terminalHeight()), "esc: back to list")
	}
	m.issuesViewport.SetWidth(width)
	m.issuesViewport.SetHeight(height)
	m.issuesViewport.SetContent(m.issuesBody())
	return joinRendered(prefix, strings.Split(m.issuesViewport.View(), "\n"), suffix)
}

func (m Model) taskHeaderLines() []string {
	width := m.lineWidth()
	header := "Task"
	page, graph := "—", "—"
	if t, ok := m.taskByID(m.selectedID); ok {
		header = "Task: " + t.Text
		if t.Container {
			header = "Task [container]: " + t.Text
		}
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
	return []string{
		m.st.title.Render(fitWidth(header, width)),
		m.st.dim.Render(fitWidth(fmt.Sprintf("page: %s  graph: %s", page, graph), width)),
	}
}

func (m Model) taskSuffixLines() []string {
	width := m.lineWidth()
	lines := make([]string, 0, 3)
	if summary := compactSummaryFor(m.selectedID, &m.data); summary != "" {
		lines = append(lines, m.st.dim.Render(fitWidth(summary, width)))
	}
	if line := m.statusLine(); line != "" {
		lines = append(lines, line)
	}
	lines = append(lines, m.actionsFooter())
	return lines
}

func (m Model) taskViewportHeight() int {
	height := m.terminalHeight() - len(m.taskHeaderLines()) - len(m.taskSuffixLines())
	if height < 1 {
		height = 1
	}
	return height
}

func (m Model) viewTask() string {
	width := m.lineWidth()
	prefix := m.taskHeaderLines()
	suffix := m.taskSuffixLines()
	height, ok := m.viewportBudget(len(prefix), len(suffix))
	if !ok {
		return m.resizePromptView(fmt.Sprintf("Need %d rows; have %d", len(prefix)+len(suffix)+1, m.terminalHeight()), "esc: back to list")
	}
	m.viewport.SetWidth(width)
	m.viewport.SetHeight(height)
	return joinRendered(prefix, strings.Split(m.viewport.View(), "\n"), suffix)
}

func (m Model) breadcrumbLines() []string {
	crumb := m.newTaskBreadcrumb()
	if crumb == "" {
		return nil
	}
	lines := make([]string, 0, 2)
	for _, line := range wrapLine(crumb, m.lineWidth()) {
		lines = append(lines, m.st.dim.Render(line))
	}
	return lines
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

func (m Model) saveFailedPrefixLines() []string {
	width := m.lineWidth()
	lines := m.breadcrumbLines()
	lines = appendWrappedLines(lines, m.st.err, "Save failed", width)
	if m.status != "" {
		lines = appendWrappedLines(lines, lipgloss.NewStyle(), m.status, width)
	}
	return lines
}

func (m Model) savePartialPrefixLines() []string {
	rec := m.recovery
	if rec == nil {
		return m.saveFailedPrefixLines()
	}
	width := m.lineWidth()
	title := rec.title()
	lines := appendWrappedLines(nil, m.st.err, title, width)
	if m.status != "" && m.status != title {
		lines = appendWrappedLines(lines, lipgloss.NewStyle(), m.status, width)
	} else if rec.err != nil {
		lines = appendWrappedLines(lines, lipgloss.NewStyle(), rec.err.Error(), width)
	}
	if rec.id != "" {
		lines = appendWrappedLines(lines, m.st.dim, "block: "+rec.id, width)
	}
	return lines
}

func (m Model) screenPrefixLines() []string {
	width := m.lineWidth()
	switch m.state {
	case stateInvalid:
		lines := m.breadcrumbLines()
		lines = append(lines, m.st.err.Render(fitWidth("Validation failed — save blocked", width)))
		if issue, ok := firstActionableIssue(m.issues); ok {
			lines = appendWrappedLines(lines, m.st.err, issueLine(issue), width)
		}
		return lines
	case stateDuplicateConfirm:
		lines := m.breadcrumbLines()
		lines = appendWrappedLines(lines, m.st.title, "Duplicate task text — confirm save", width)
		lines = appendWrappedLines(lines, m.st.select_, "Warning: "+m.duplicateWarning, width)
		return lines
	case stateEditorFailed:
		lines := m.breadcrumbLines()
		lines = appendWrappedLines(lines, m.st.err, "Editor failed", width)
		if m.status != "" {
			lines = appendWrappedLines(lines, lipgloss.NewStyle(), m.status, width)
		}
		return lines
	case stateSaveFailed:
		return m.saveFailedPrefixLines()
	case stateSavePartial:
		return m.savePartialPrefixLines()
	case stateSaveUncertain:
		lines := appendWrappedLines(nil, m.st.err, "Save outcome unknown", width)
		if m.status != "" {
			lines = appendWrappedLines(lines, lipgloss.NewStyle(), m.status, width)
		}
		return lines
	}
	return nil
}

func (m Model) screenViewportHeight() int {
	height := m.terminalHeight() - len(m.screenPrefixLines()) - 1
	if height < 1 {
		height = 1
	}
	return height
}

func (m Model) renderScreenWithViewport(content, cancelHint string) string {
	width := m.lineWidth()
	prefix := m.screenPrefixLines()
	suffix := []string{m.actionsFooter()}
	height, ok := m.viewportBudget(len(prefix), len(suffix))
	if !ok {
		return m.resizePromptView(fmt.Sprintf("Need %d rows; have %d", len(prefix)+len(suffix)+1, m.terminalHeight()), cancelHint)
	}
	m.viewport.SetWidth(width)
	m.viewport.SetHeight(height)
	if content != "" {
		m.viewport.SetContent(content)
	}
	return joinRendered(prefix, strings.Split(m.viewport.View(), "\n"), suffix)
}

func (m Model) viewInvalid() string {
	return m.renderScreenWithViewport("", "esc: discard  e: re-edit")
}

func (m Model) viewDuplicateConfirm() string {
	if !m.confirmationFits() {
		return m.confirmationResizePrompt("esc: discard")
	}
	return m.renderScreenWithViewport("", "esc: discard")
}

func (m Model) viewEditorFailed() string {
	return m.renderScreenWithViewport("", "esc: discard  e: re-edit")
}

func (m Model) viewSaveFailed() string {
	return m.renderScreenWithViewport("", "esc: discard  s: retry save")
}

func (m Model) viewSavePartial() string {
	rec := m.recovery
	if rec == nil {
		m.state = stateSaveFailed
		return m.viewSaveFailed()
	}
	return m.renderScreenWithViewport(Highlight(rec.content, m.th), "esc: dismiss  s: repair")
}

func (m Model) viewSaveUncertain() string {
	content := Highlight(m.editedContent, m.th)
	if len(m.issues) > 0 {
		content = Highlight(m.editedContent, m.th) + "\n\n" + issuesText(m.issues, m.st)
	}
	return m.renderScreenWithViewport(content, "esc: discard draft  r: reload")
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

func (m Model) conflictHeaderLines() []string {
	width := m.lineWidth()
	title := "Remote content changed — save blocked"
	switch m.conflictAction {
	case actionComplete:
		title = "Remote content changed — complete blocked"
	case actionDelete:
		title = "Remote content changed — delete blocked"
	}
	subtitle := "The task block was changed by another writer since the TUI loaded it."
	if m.conflictMissing {
		subtitle = "The task block no longer exists in its backend."
	}
	return []string{
		m.st.err.Render(fitWidth(title, width)),
		fitWidth(subtitle, width),
	}
}

func (m Model) conflictViewportHeight() int {
	height := m.terminalHeight() - len(m.conflictHeaderLines()) - 1
	if height < 1 {
		height = 1
	}
	return height
}

func (m Model) viewConflict() string {
	width := m.lineWidth()
	prefix := m.conflictHeaderLines()
	suffix := []string{m.actionsFooter()}
	height, ok := m.viewportBudget(len(prefix), len(suffix))
	if !ok {
		return m.resizePromptView(fmt.Sprintf("Need 4 rows; have %d", m.terminalHeight()), "esc: cancel")
	}
	m.conflictViewport.SetWidth(width)
	m.conflictViewport.SetHeight(height)
	m.conflictViewport.SetContent(m.conflictBody())
	return joinRendered(prefix, strings.Split(m.conflictViewport.View(), "\n"), suffix)
}

func (m Model) viewSaving() string {
	return m.st.dim.Render(fitWidth(m.spinner.View()+" "+m.status, m.lineWidth()))
}

func (m Model) viewReloadFailed() string {
	title := m.reloadAction.reloadFailureTitle()
	if m.recovery != nil {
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
		m.actionsFooter()
}

func (m Model) taskSourceLabel(id, fallback string) string {
	if strings.TrimSpace(fallback) != "" {
		return fallback
	}
	graphName := m.data.GraphOf[id]
	if src, ok := findSource(m.data, graphName); ok {
		return sourceLabel(src)
	}
	if strings.TrimSpace(graphName) != "" {
		return graphName
	}
	if t, ok := m.taskByID(id); ok && strings.TrimSpace(t.Graph) != "" {
		if src, ok := findSource(m.data, t.Graph); ok {
			return sourceLabel(src)
		}
		return t.Graph
	}
	return "default"
}

const confirmationResizeStatus = "resize terminal to confirm"

func (m Model) completeConfirmBodyLines() []string {
	width := m.lineWidth()
	lines := appendWrappedLines(nil, m.st.title, "Complete task — confirmation", width)
	lines = appendWrappedLines(lines, lipgloss.NewStyle(), fmt.Sprintf("Complete %q?", m.actionText), width)
	page := m.data.PageOf[m.selectedID]
	if page == "" {
		page = "—"
	}
	source := m.taskSourceLabel(m.selectedID, "")
	lines = appendWrappedLines(lines, m.st.dim, fmt.Sprintf("Source: %s  Page: %s", source, page), width)
	lines = appendWrappedLines(lines, m.st.dim, "This marks the block DONE and removes it from the Task list.", width)
	for i, line := range m.completeWarningLines() {
		style := m.st.dim
		if i == 0 {
			style = m.st.select_
		}
		lines = appendWrappedLines(lines, style, line, width)
	}
	return lines
}

func (m Model) deleteConfirmBodyLines() []string {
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
	lines := appendWrappedLines(nil, m.st.err, "Delete task — confirmation", width)
	lines = appendWrappedLines(lines, lipgloss.NewStyle(), fmt.Sprintf("Delete %q?", title), width)
	lines = appendWrappedLines(lines, m.st.dim, fmt.Sprintf("Source: %s  Page: %s", source, page), width)
	lines = appendWrappedLines(lines, m.st.dim, "This removes the block and every affected descendant from its backend.", width)
	for _, line := range m.deleteScopeLines(scope) {
		style := m.st.dim
		if strings.HasPrefix(line, "Affected descendants: unknown") || strings.HasPrefix(line, "Broken references") {
			style = m.st.err
		}
		lines = appendWrappedLines(lines, style, line, width)
	}
	return lines
}

func (m Model) confirmationRequiredLines() int {
	switch m.state {
	case stateCompleteConfirm:
		return len(m.completeConfirmBodyLines()) + 1
	case stateDeleteConfirm:
		return len(m.deleteConfirmBodyLines()) + 1
	case stateDuplicateConfirm:
		return len(m.screenPrefixLines()) + 2
	default:
		return 0
	}
}

func (m Model) confirmationFits() bool {
	switch m.state {
	case stateCompleteConfirm, stateDeleteConfirm, stateDuplicateConfirm:
		return m.confirmationRequiredLines() <= m.terminalHeight()
	default:
		return true
	}
}

func (m Model) confirmationResizePrompt(cancel string) string {
	detail := fmt.Sprintf("Need %d rows; have %d", m.confirmationRequiredLines(), m.terminalHeight())
	if m.statusPersistent && m.status == confirmationResizeStatus {
		detail = m.status
	}
	return m.resizePromptView(detail, cancel)
}

func (m Model) viewCompleteConfirm() string {
	if !m.confirmationFits() {
		return m.confirmationResizePrompt("esc/n: cancel")
	}
	lines := append(m.completeConfirmBodyLines(), m.actionsFooter())
	return strings.Join(lines, "\n")
}

func (m Model) viewDeleteConfirm() string {
	if !m.confirmationFits() {
		return m.confirmationResizePrompt("esc/n: cancel")
	}
	lines := append(m.deleteConfirmBodyLines(), m.actionsFooter())
	return strings.Join(lines, "\n")
}

func (m Model) helpContent() (string, []string) {
	lines := []string{
		"?: close this help",
		"esc: close help",
		"ctrl+c: quit",
	}
	lines = append(lines, m.helpContextLines()...)
	for _, action := range m.stateActions() {
		if line := action.helpLine(); line != "" {
			lines = append(lines, line)
		}
	}
	return m.helpTitle(), lines
}

func (m Model) helpBody() string {
	_, lines := m.helpContent()
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		out = append(out, "  "+termtext.Line(line))
	}
	return strings.Join(out, "\n")
}

func (m Model) helpViewportHeight() int {
	return m.terminalHeight() - 2
}

func (m Model) viewHelp() string {
	title, _ := m.helpContent()
	width := m.lineWidth()
	prefix := []string{m.st.title.Render(fitWidth(title, width))}
	suffix := []string{m.footerLine([]string{"j/k: scroll", "esc: close", "?: close"})}
	height, ok := m.viewportBudget(len(prefix), len(suffix))
	if !ok {
		return m.resizePromptView(fmt.Sprintf("Need 3 rows; have %d", m.terminalHeight()), "esc: close")
	}
	m.helpViewport.SetWidth(width)
	m.helpViewport.SetHeight(height)
	m.helpViewport.SetContent(m.helpBody())
	return joinRendered(prefix, strings.Split(m.helpViewport.View(), "\n"), suffix)
}
