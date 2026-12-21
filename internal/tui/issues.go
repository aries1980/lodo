package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/parse"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/termtext"
)

type issueEntry struct {
	Index         int
	Issue         resolve.Issue
	Title         string
	Source        string
	Page          string
	Kind          string
	Category      string
	CategoryLabel string
	KindLabel     string
	Short         string
}

type issueContextLocation struct {
	source    string
	hasSource bool
	page      string
	targetID  string
}

func parseIssueContext(ctx string, data *Data) issueContextLocation {
	loc := issueContextLocation{}
	rest := strings.TrimSpace(ctx)
	for _, source := range data.Sources {
		name := strings.TrimSpace(source.Name)
		if name == "" {
			continue
		}
		prefix := "graph " + name + ", "
		if strings.HasPrefix(rest, prefix) {
			loc.source = name
			loc.hasSource = true
			rest = strings.TrimPrefix(rest, prefix)
			break
		}
	}
	if !loc.hasSource {
		if after, ok := strings.CutPrefix(rest, "graph "); ok {
			if name, tail, ok := strings.Cut(after, ", "); ok {
				loc.source = strings.TrimSpace(name)
				loc.hasSource = loc.source != ""
				rest = tail
			}
		}
	}
	switch {
	case strings.HasPrefix(rest, "page "):
		page := strings.TrimPrefix(rest, "page ")
		if name, id, ok := strings.Cut(page, ", block "); ok {
			loc.page = strings.TrimSpace(name)
			loc.targetID = strings.TrimSpace(id)
		} else {
			loc.page = strings.TrimSpace(page)
		}
	case strings.HasPrefix(rest, "task "):
		loc.targetID = strings.TrimSpace(strings.TrimPrefix(rest, "task "))
	case strings.HasPrefix(rest, "block "):
		loc.targetID = strings.TrimSpace(strings.TrimPrefix(rest, "block "))
	}
	return loc
}

func issueSourceLabel(data *Data, loc issueContextLocation) string {
	if loc.hasSource && loc.source != "" {
		for _, source := range data.Sources {
			if source.Name == loc.source {
				return sourceLabel(source)
			}
		}
		return termtext.Line(loc.source)
	}
	if loc.targetID != "" {
		if graphName, ok := data.GraphOf[loc.targetID]; ok {
			if source, found := findSource(*data, graphName); found {
				return sourceLabel(source)
			}
			if strings.TrimSpace(graphName) != "" {
				return termtext.Line(graphName)
			}
			if len(data.Sources) == 1 {
				return sourceLabel(data.Sources[0])
			}
			if len(data.Sources) == 0 {
				return "default"
			}
		}
	}
	if len(data.Sources) == 1 {
		return sourceLabel(data.Sources[0])
	}
	return "default"
}

func issuePageLabel(data *Data, loc issueContextLocation) string {
	if loc.page != "" {
		return termtext.Line(loc.page)
	}
	if loc.targetID != "" {
		if page := data.PageOf[loc.targetID]; page != "" {
			return termtext.Line(page)
		}
	}
	return "—"
}

func issueBlockTitle(content string) string {
	for _, line := range strings.Split(content, "\n") {
		if parse.IsPropLine(line) {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if marker := parse.MarkerInLine(trimmed); marker != "" {
			trimmed = strings.TrimSpace(trimmed[len(marker):])
		}
		if trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func issueQuotedTitle(detail string) string {
	trimmed := strings.TrimSpace(detail)
	if !strings.HasPrefix(trimmed, `"`) {
		return ""
	}
	rest := trimmed[1:]
	idx := strings.Index(rest, `" has no duration::`)
	if idx <= 0 {
		return ""
	}
	return rest[:idx]
}

func issueKindLabel(kind string) string {
	switch kind {
	case resolve.IssueMissingDuration:
		return "No duration"
	case resolve.IssueMissingBlockID:
		return "Missing block ID"
	case resolve.IssueBadProperty:
		return "Bad property value"
	case resolve.IssueUnknownProperty:
		return "Unknown property"
	case resolve.IssueUnknownTimeMap:
		return "Unknown time map"
	case resolve.IssueMissingTimeMapsPage:
		return "Missing Time Maps page"
	case resolve.IssueDefaultMapCount:
		return "Default Time Map count"
	case resolve.IssueDuplicateMap:
		return "Duplicate Time Map"
	case resolve.IssueBadWindow:
		return "Bad Time Map window"
	case resolve.IssueBadTimeMap:
		return "Bad Time Map"
	case resolve.IssueBadDefault:
		return "Bad default value"
	case resolve.IssueUnknownDependency:
		return "Unknown dependency"
	case resolve.IssueDependencyCycle:
		return "Dependency cycle"
	default:
		return kind
	}
}

func issueCategoryFor(is resolve.Issue) (category, label string) {
	switch is.Kind {
	case resolve.IssueMissingDuration, resolve.IssueMissingBlockID,
		resolve.IssueDependencyCycle, resolve.IssueUnknownDependency:
		return "excluded", "Excluded block"
	case resolve.IssueBadProperty:
		if strings.Contains(strings.ToLower(is.Detail), "not scheduled") {
			return "excluded", "Excluded block"
		}
	}
	return "warning", "Warning"
}

func issueTitleFor(data *Data, is resolve.Issue, loc issueContextLocation, page string) string {
	if loc.targetID != "" {
		for _, task := range data.Tasks {
			if task.ID == loc.targetID && strings.TrimSpace(task.Text) != "" {
				return termtext.Line(task.Text)
			}
		}
		if block, ok := data.Blocks[loc.targetID]; ok && block != nil {
			if title := issueBlockTitle(block.Content); title != "" {
				return termtext.Line(title)
			}
		}
	}
	if title := issueQuotedTitle(is.Detail); title != "" {
		return termtext.Line(title)
	}
	if loc.page != "" {
		return termtext.Line(loc.page)
	}
	if page != "" && page != "—" {
		return page
	}
	return issueKindLabel(is.Kind)
}

func issueShortDetail(detail string) string {
	detail = strings.Join(strings.Fields(termtext.Line(detail)), " ")
	if detail == "" {
		return ""
	}
	runes := []rune(detail)
	if len(runes) > 96 {
		detail = string(runes[:95]) + "…"
	}
	return detail
}

func issueShortExplanation(is resolve.Issue) string {
	label := issueKindLabel(is.Kind)
	detail := issueShortDetail(is.Detail)
	if detail == "" {
		return label
	}
	return label + " — " + detail
}

func issueGuidance(kind string) string {
	switch kind {
	case resolve.IssueMissingDuration:
		return "Keep as a note or add duration:: 30m."
	case resolve.IssueMissingBlockID:
		return "Give the block a UUID in the task backend so lodo can track it across runs."
	case resolve.IssueBadProperty:
		return "Correct or remove the invalid property value in the task backend."
	case resolve.IssueUnknownProperty:
		return "Lodo leaves this property alone; no change is required."
	case resolve.IssueUnknownTimeMap:
		return "Fix time-map:: to name a Time Map defined on the Time Maps page, or remove the property."
	case resolve.IssueMissingTimeMapsPage:
		return "Create the configured Time Maps page or point time_maps_page at the page that defines the maps."
	case resolve.IssueDefaultMapCount:
		return "Mark exactly one Time Map with default:: true on the Time Maps page."
	case resolve.IssueDuplicateMap:
		return "Rename one of the duplicate Time Maps so both names slugify differently."
	case resolve.IssueBadWindow:
		return "Fix the Time Map window line to use the supported weekday and time range syntax."
	case resolve.IssueBadTimeMap:
		return "Give the Time Map block a name that slugifies to a non-empty key."
	case resolve.IssueBadDefault:
		return "Set default:: to true or false on the Time Map block."
	case resolve.IssueUnknownDependency:
		return "Point depends:: at an existing Task or a DONE/CANCELLED block."
	case resolve.IssueDependencyCycle:
		return "Break the depends:: or order:: sequential chain that forms the cycle."
	default:
		return "Review the block in the task backend; lodo leaves it unchanged."
	}
}

func buildIssueEntry(data *Data, index int, is resolve.Issue) issueEntry {
	loc := parseIssueContext(is.Context, data)
	source := issueSourceLabel(data, loc)
	page := issuePageLabel(data, loc)
	category, categoryLabel := issueCategoryFor(is)
	return issueEntry{
		Index:         index,
		Issue:         is,
		Title:         issueTitleFor(data, is, loc, page),
		Source:        source,
		Page:          page,
		Kind:          termtext.Line(is.Kind),
		Category:      category,
		CategoryLabel: categoryLabel,
		KindLabel:     issueKindLabel(is.Kind),
		Short:         issueShortExplanation(is),
	}
}

func issueEntries(data *Data) []issueEntry {
	entries := make([]issueEntry, len(data.Issues))
	for i, is := range data.Issues {
		entries[i] = buildIssueEntry(data, i, is)
	}
	return entries
}

func filterIssueEntries(entries []issueEntry, query string) []issueEntry {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return entries
	}
	out := make([]issueEntry, 0, len(entries))
	for _, entry := range entries {
		haystack := strings.ToLower(strings.Join([]string{
			entry.Title, entry.Source, entry.Page, entry.Kind, entry.Category,
			entry.CategoryLabel, entry.KindLabel, entry.Short,
			entry.Issue.Context, entry.Issue.Detail,
		}, "\n"))
		if strings.Contains(haystack, q) {
			out = append(out, entry)
		}
	}
	return out
}

func (m Model) visibleIssueEntries() []issueEntry {
	return filterIssueEntries(issueEntries(&m.data), m.issueFilter)
}

func issueVisibleIndex(entries []issueEntry, selected int) int {
	for i, entry := range entries {
		if entry.Index == selected {
			return i
		}
	}
	return -1
}

func issueEntrySelected(entries []issueEntry, selected int) (issueEntry, bool) {
	if idx := issueVisibleIndex(entries, selected); idx >= 0 {
		return entries[idx], true
	}
	if len(entries) > 0 {
		return entries[0], true
	}
	return issueEntry{}, false
}

func issueEntryTextLines(entry issueEntry, selected bool, width int) (head, body []string) {
	prefix := "  "
	if selected {
		prefix = "> "
	}
	title := entry.Title
	if strings.TrimSpace(title) == "" {
		title = entry.KindLabel
	}
	headLine := fmt.Sprintf("%s%s  [%s]  %s", prefix, termtext.Line(title), entry.Category, termtext.Line(entry.Kind))
	bodyLine := fmt.Sprintf("  %s / %s  %s", termtext.Line(entry.Source), termtext.Line(entry.Page), termtext.Line(entry.Short))
	return wrapLine(headLine, width), wrapLine(bodyLine, width)
}

func (m Model) issueEntryLines(entry issueEntry, selected bool, width int) []string {
	head, body := issueEntryTextLines(entry, selected, width)
	lines := make([]string, 0, len(head)+len(body))
	for _, line := range head {
		if selected {
			line = m.st.select_.Render(line)
		}
		lines = append(lines, line)
	}
	for _, line := range body {
		lines = append(lines, m.st.dim.Render(line))
	}
	return lines
}

func (m Model) issuesListContent(entries []issueEntry) string {
	width := m.lineWidth()
	if len(m.data.Issues) == 0 {
		return m.st.dim.Render(fitWidth("No graph issues.", width))
	}
	if len(entries) == 0 {
		return m.st.dim.Render(fitWidth("No issues match the current filter.  Esc: clear filter", width))
	}
	var lines []string
	for _, entry := range entries {
		lines = append(lines, m.issueEntryLines(entry, entry.Index == m.issueSelected, width)...)
	}
	return strings.Join(lines, "\n")
}

func (m Model) issuesHeader(entries []issueEntry) string {
	width := m.lineWidth()
	st := m.st
	total := len(m.data.Issues)
	count := countLabel(total, "issue", "issues")
	if m.issueFilter != "" {
		count = fmt.Sprintf("%d of %d", len(entries), total)
	}
	title := styledHeaderPiece("Issues", st.title)
	countPiece := styledHeaderPiece(count, st.dim)
	query := ""
	if m.issueFiltering || m.issueFilter != "" {
		query = "/" + termtext.Line(m.issueFilter)
	}
	var queryPiece *headerPiece
	if query != "" {
		piece := styledHeaderPiece(query, st.select_)
		queryPiece = &piece
	}
	var categoryPiece *headerPiece
	if total > 0 {
		excluded, warnings := 0, 0
		for _, entry := range entries {
			if entry.Category == "excluded" {
				excluded++
			} else {
				warnings++
			}
		}
		summary := fmt.Sprintf("%d excluded, %d %s", excluded, warnings, map[bool]string{true: "warning", false: "warnings"}[warnings == 1])
		piece := styledHeaderPiece(summary, st.dim)
		categoryPiece = &piece
	}
	var locPiece *headerPiece
	if entry, ok := issueEntrySelected(entries, m.issueSelected); ok {
		piece := styledHeaderPiece(termtext.Line(entry.Source+" / "+entry.Page), st.dim)
		locPiece = &piece
	}
	leftSets := make([][]headerPiece, 0, 4)
	withOptional := func(useQuery, useCategory bool) []headerPiece {
		pieces := []headerPiece{title, countPiece}
		if useQuery && queryPiece != nil {
			pieces = append(pieces, *queryPiece)
		}
		if useCategory && categoryPiece != nil {
			pieces = append(pieces, *categoryPiece)
		}
		return pieces
	}
	leftSets = append(leftSets,
		withOptional(true, true),
		withOptional(true, false),
		withOptional(false, true),
		withOptional(false, false),
	)
	gap := 2
	for _, gapTry := range []int{gap, 1} {
		for _, pieces := range leftSets {
			left, leftWidth := joinHeaderPieces(pieces, gapTry)
			right, rightWidth := "", 0
			if locPiece != nil {
				right = locPiece.rendered
				rightWidth = locPiece.width
			}
			if leftWidth+gapTry+rightWidth <= width {
				if right == "" {
					return left
				}
				space := width - leftWidth - rightWidth
				return left + strings.Repeat(" ", space) + right
			}
			if leftWidth <= width && rightWidth > 0 {
				return left
			}
		}
	}
	plain := "Issues  " + count
	return st.title.Render(fitWidth(plain, width))
}

func joinHeaderPieces(pieces []headerPiece, gap int) (string, int) {
	if len(pieces) == 0 {
		return "", 0
	}
	var b strings.Builder
	total := 0
	for i, piece := range pieces {
		if i > 0 {
			b.WriteString(strings.Repeat(" ", gap))
			total += gap
		}
		b.WriteString(piece.rendered)
		total += piece.width
	}
	return b.String(), total
}

func issueSelectionLineRange(entries []issueEntry, selected, width int) (int, int, bool) {
	line := 0
	for _, entry := range entries {
		head, body := issueEntryTextLines(entry, entry.Index == selected, width)
		count := len(head) + len(body)
		if entry.Index == selected {
			return line, line + count, true
		}
		line += count
	}
	return 0, 0, false
}

func (m *Model) ensureIssueVisible(entries []issueEntry) {
	start, end, ok := issueSelectionLineRange(entries, m.issueSelected, m.lineWidth())
	if !ok {
		return
	}
	height := m.issuesViewport.Height()
	if height < 1 {
		height = 1
	}
	offset := m.issuesViewport.YOffset()
	if start < offset {
		offset = start
	}
	if end > offset+height {
		offset = end - height
	}
	if offset < 0 {
		offset = 0
	}
	m.issuesViewport.SetYOffset(offset)
}

func (m *Model) refreshIssueList() {
	entries := m.visibleIssueEntries()
	if len(entries) > 0 && issueVisibleIndex(entries, m.issueSelected) < 0 {
		m.issueSelected = entries[0].Index
	}
	m.issuesViewport.SetContent(m.issuesListContent(entries))
	if len(entries) > 0 {
		m.ensureIssueVisible(entries)
	}
}

func (m *Model) openIssues() {
	m.state = stateIssues
	m.issueFiltering = false
	m.resizeOverlays()
	m.issuesViewport.SetHeight(max(m.issuesViewportHeight(), 1))
	m.refreshIssueList()
}

func (m *Model) closeIssues() {
	m.issueFiltering = false
	m.state = stateList
}

func (m *Model) moveIssueSelection(delta int) {
	entries := m.visibleIssueEntries()
	if len(entries) == 0 {
		return
	}
	idx := issueVisibleIndex(entries, m.issueSelected)
	if idx < 0 {
		idx = 0
	} else {
		idx += delta
	}
	if idx < 0 {
		idx = 0
	}
	if idx >= len(entries) {
		idx = len(entries) - 1
	}
	m.issueSelected = entries[idx].Index
	m.issuesViewport.SetContent(m.issuesListContent(entries))
	m.ensureIssueVisible(entries)
}

func (m *Model) selectIssueEdge(last bool) {
	entries := m.visibleIssueEntries()
	if len(entries) == 0 {
		return
	}
	if last {
		m.issueSelected = entries[len(entries)-1].Index
	} else {
		m.issueSelected = entries[0].Index
	}
	m.issuesViewport.SetContent(m.issuesListContent(entries))
	m.ensureIssueVisible(entries)
}

func (m Model) issuePageStep() int {
	step := m.issuesViewport.Height() / 2
	if step < 1 {
		step = 1
	}
	return step
}

func (m *Model) appendIssueFilter(text string) {
	text = termtext.Line(text)
	if text == "" {
		return
	}
	m.issueFilter += text
	m.refreshIssueList()
}

func (m *Model) backspaceIssueFilter() {
	if m.issueFilter == "" {
		return
	}
	runes := []rune(m.issueFilter)
	m.issueFilter = string(runes[:len(runes)-1])
	m.refreshIssueList()
}

func (m *Model) clearIssueFilter() {
	m.issueFilter = ""
	m.refreshIssueList()
}

func (m Model) updateIssueFilterKey(msg tea.KeyPressMsg, key string) (tea.Model, tea.Cmd) {
	switch key {
	case "ctrl+c":
		return m.quit()
	case "esc":
		m.issueFiltering = false
		m.clearIssueFilter()
		return m, nil
	case "enter":
		m.issueFiltering = false
		return m, nil
	case "backspace":
		m.backspaceIssueFilter()
		return m, nil
	case "ctrl+u":
		m.clearIssueFilter()
		return m, nil
	case "space":
		m.appendIssueFilter(" ")
		return m, nil
	}
	if msg.Text != "" && msg.Mod&(tea.ModCtrl|tea.ModAlt) == 0 {
		m.appendIssueFilter(msg.Text)
	}
	return m, nil
}

func (m *Model) openIssueDetail(entry issueEntry) {
	m.issueSelected = entry.Index
	m.state = stateIssueDetail
	m.issueDetailViewport.SetWidth(m.lineWidth())
	m.issueDetailViewport.SetHeight(max(m.issueDetailViewportHeight(), 1))
	m.issueDetailViewport.SetContent(m.issueDetailBody(entry))
	m.issueDetailViewport.GotoTop()
}

func (m *Model) closeIssueDetail() {
	m.state = stateIssues
	m.issueDetailViewport.GotoTop()
	m.issuesViewport.SetContent(m.issuesListContent(m.visibleIssueEntries()))
}

func (m Model) issueDetailEntry() (issueEntry, int, bool) {
	entries := m.visibleIssueEntries()
	idx := issueVisibleIndex(entries, m.issueSelected)
	if idx < 0 {
		if len(entries) == 0 {
			return issueEntry{}, 0, false
		}
		idx = 0
	}
	return entries[idx], entries[idx].Index + 1, true
}

func (m Model) issueDetailHeaderLines() []string {
	width := m.lineWidth()
	title := "Issue"
	if entry, ordinal, ok := m.issueDetailEntry(); ok {
		title = fmt.Sprintf("Issue %d of %d: %s", ordinal, len(m.data.Issues), termtext.Line(entry.Title))
	}
	return []string{m.st.title.Render(fitWidth(title, width))}
}

func (m Model) issueDetailViewportHeight() int {
	height := m.terminalHeight() - len(m.issueDetailHeaderLines()) - 1
	if height < 1 {
		height = 1
	}
	return height
}

func wrapIssueDetailLines(lines []string, width int) []string {
	var out []string
	for _, line := range lines {
		if line == "" {
			out = append(out, "")
			continue
		}
		out = append(out, wrapLine(line, width)...)
	}
	return out
}

func (m Model) issueDetailBody(entry issueEntry) string {
	width := m.lineWidth()
	lines := []string{
		"Title: " + termtext.Line(entry.Title),
		fmt.Sprintf("Source: %s  Page: %s", entry.Source, entry.Page),
		fmt.Sprintf("Kind: %s  Category: %s (%s)", entry.Kind, entry.Category, entry.CategoryLabel),
		"Context: " + termtext.Line(entry.Issue.Context),
		"",
		"Explanation:",
		termtext.Line(entry.Issue.Detail),
		"",
		"Guidance:",
		termtext.Line(issueGuidance(entry.Issue.Kind)),
	}
	return strings.Join(wrapIssueDetailLines(lines, width), "\n")
}

func (m Model) issuesViewportHeight() int {
	return m.terminalHeight() - 2
}

func (m Model) viewIssues() string {
	width := m.lineWidth()
	entries := m.visibleIssueEntries()
	prefix := []string{m.issuesHeader(entries)}
	suffix := []string{m.actionsFooter()}
	height, ok := m.viewportBudget(len(prefix), len(suffix))
	if !ok {
		return m.resizePromptView(fmt.Sprintf("Need 3 rows; have %d", m.terminalHeight()), "esc/q: back to list")
	}
	m.issuesViewport.SetWidth(width)
	m.issuesViewport.SetHeight(height)
	m.issuesViewport.SetContent(m.issuesListContent(entries))
	return joinRendered(prefix, strings.Split(m.issuesViewport.View(), "\n"), suffix)
}

func (m Model) viewIssueDetail() string {
	width := m.lineWidth()
	entry, _, ok := m.issueDetailEntry()
	if !ok {
		return m.viewIssues()
	}
	prefix := m.issueDetailHeaderLines()
	suffix := []string{m.actionsFooter()}
	height, ok := m.viewportBudget(len(prefix), len(suffix))
	if !ok {
		return m.resizePromptView(fmt.Sprintf("Need 3 rows; have %d", m.terminalHeight()), "esc/q: back to issues")
	}
	m.issueDetailViewport.SetWidth(width)
	m.issueDetailViewport.SetHeight(height)
	m.issueDetailViewport.SetContent(m.issueDetailBody(entry))
	return joinRendered(prefix, strings.Split(m.issueDetailViewport.View(), "\n"), suffix)
}

func (m Model) issueFilterActions() []hintAction {
	return []hintAction{
		footerAction("enter", "apply", "apply filter"),
		footerAction("esc", "clear", "clear filter"),
		footerAction("ctrl+u", "reset", "reset filter"),
	}
}
