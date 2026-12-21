package tui

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/aries1980/lodo/internal/termtext"
)

type pickerState struct {
	title        string
	options      []string
	values       []string
	cursor       int
	footer       string
	query        string
	creatable    bool
	timeMapsPage string
}

const (
	pickerSelectFooter   = "type: filter  enter: select  esc: back  q: quit  ?: help"
	pickerApplyFooter    = "type: filter  enter: apply  esc: back  q: quit  ?: help"
	pickerDestPageFooter = "type: filter  Enter: use and save  esc: back  q: quit  ?: help"
)

type pickerEntry struct {
	label  string
	value  string
	create bool
}

func (p *pickerState) reset() {
	p.title = ""
	p.options = nil
	p.values = nil
	p.cursor = 0
	p.footer = ""
	p.query = ""
	p.creatable = false
	p.timeMapsPage = ""
}

func (p *pickerState) set(title string, options, values []string, cursor int, footer string) {
	p.title = title
	p.options = options
	p.values = values
	p.cursor = cursor
	p.footer = footer
	p.query = ""
	p.creatable = false
	p.timeMapsPage = ""
	p.clampCursor()
}

func (p *pickerState) filtered() []pickerEntry {
	q := strings.ToLower(strings.TrimSpace(p.query))
	exact := make([]pickerEntry, 0, len(p.options))
	partial := make([]pickerEntry, 0, len(p.options))
	for i, label := range p.options {
		value := ""
		if i < len(p.values) {
			value = p.values[i]
		}
		if q == "" || strings.Contains(strings.ToLower(label), q) {
			entry := pickerEntry{label: label, value: value}
			if q != "" && strings.EqualFold(strings.TrimSpace(label), q) {
				exact = append(exact, entry)
			} else {
				partial = append(partial, entry)
			}
		}
	}
	out := exact
	out = append(out, partial...)
	if p.creatable && q != "" && len(out) == 0 && !isTimeMapsPageName(q, p.timeMapsPage) {
		out = append(out, pickerEntry{
			label:  fmt.Sprintf("+ create page %q", strings.TrimSpace(p.query)),
			value:  newPageMarker,
			create: true,
		})
	}
	return out
}

func (p pickerState) feedback() (string, bool) {
	q := strings.TrimSpace(p.query)
	if q == "" {
		return "", false
	}
	if p.timeMapsPage != "" && isTimeMapsPageName(q, p.timeMapsPage) {
		return "cannot add tasks to the Time Maps page", true
	}
	if entry, ok := p.selectedEntry(); ok && !entry.create && strings.EqualFold(strings.TrimSpace(entry.label), q) {
		return fmt.Sprintf("%s exists — Enter to use it", entry.label), false
	}
	return "", false
}

func (p *pickerState) clampCursor() {
	n := len(p.filtered())
	switch {
	case n == 0:
		p.cursor = 0
	case p.cursor < 0:
		p.cursor = 0
	case p.cursor >= n:
		p.cursor = n - 1
	}
}

func (p *pickerState) moveUp() {
	if p.cursor > 0 {
		p.cursor--
	}
	p.clampCursor()
}

func (p *pickerState) moveDown() {
	p.clampCursor()
	if p.cursor < len(p.filtered())-1 {
		p.cursor++
	}
}

func (p *pickerState) moveBy(delta int) {
	p.clampCursor()
	n := len(p.filtered())
	if n == 0 {
		return
	}
	p.cursor += delta
	if p.cursor < 0 {
		p.cursor = 0
	}
	if p.cursor >= n {
		p.cursor = n - 1
	}
}

func (p *pickerState) gotoTop() {
	p.cursor = 0
}

func (p *pickerState) gotoBottom() {
	n := len(p.filtered())
	if n == 0 {
		p.cursor = 0
		return
	}
	p.cursor = n - 1
}

func (p *pickerState) appendQuery(text string) {
	text = termtext.Line(text)
	if text == "" {
		return
	}
	p.query += text
	p.cursor = 0
	p.clampCursor()
}

func (p *pickerState) backspaceQuery() {
	if p.query == "" {
		return
	}
	_, size := utf8.DecodeLastRuneInString(p.query)
	if size > 0 {
		p.query = p.query[:len(p.query)-size]
	}
	p.cursor = 0
	p.clampCursor()
}

func (p *pickerState) clearQuery() {
	p.query = ""
	p.cursor = 0
	p.clampCursor()
}

func (p pickerState) selectedEntry() (pickerEntry, bool) {
	entries := p.filtered()
	if len(entries) == 0 {
		return pickerEntry{}, false
	}
	cursor := p.cursor
	if cursor < 0 {
		cursor = 0
	}
	if cursor >= len(entries) {
		cursor = len(entries) - 1
	}
	return entries[cursor], true
}

func (p pickerState) selectedValue() (string, bool) {
	entry, ok := p.selectedEntry()
	if !ok {
		return "", false
	}
	return entry.value, true
}

func (p pickerState) newPageName() string {
	return termtext.Line(strings.TrimSpace(p.query))
}

func (m Model) pickerBaseLines() int {
	lines := 2 // title and footer
	if m.pickerBreadcrumb() != "" {
		lines++
	}
	if m.picker.query != "" {
		lines++
	}
	if feedback, _ := m.picker.feedback(); feedback != "" {
		lines++
	}
	return lines
}

func (m Model) pickerWindowSize() int {
	height := m.height
	if height <= 0 {
		height = 24
	}
	avail := height - m.pickerBaseLines()
	if avail < 1 {
		avail = 1
	}
	return avail
}

func (m Model) pickWindow() (start, end int, moreAbove, moreBelow bool) {
	n := len(m.picker.filtered())
	if n == 0 {
		return 0, 0, false, false
	}
	cursor := m.picker.cursor
	if cursor < 0 {
		cursor = 0
	}
	if cursor >= n {
		cursor = n - 1
	}
	avail := m.pickerWindowSize()
	if n <= avail {
		return 0, n, false, false
	}
	canIndicate := avail >= 3
	indicatorLines := 0
	if canIndicate {
		indicatorLines = 2
	}
	win := avail - indicatorLines
	if win < 1 {
		win = 1
	}
	start = cursor - (win-1)/2
	if start < 0 {
		start = 0
	}
	if start+win > n {
		start = n - win
	}
	end = start + win
	if end > n {
		end = n
	}
	if !canIndicate {
		return start, end, false, false
	}
	return start, end, start > 0, end < n
}

func (m Model) pickerView() string {
	entries := m.picker.filtered()
	start, end, moreAbove, moreBelow := m.pickWindow()
	width := m.width
	if width <= 0 {
		width = 80
	}
	var sb strings.Builder
	sb.WriteString(m.st.title.Render(fitWidth(m.picker.title, width)) + "\n")
	if crumb := m.pickerBreadcrumb(); crumb != "" {
		sb.WriteString(m.st.dim.Render(fitWidth(crumb, width)) + "\n")
	}
	if m.picker.query != "" {
		sb.WriteString(m.st.dim.Render(fitWidth(fmt.Sprintf("Filter: %s  (%d of %d)", m.picker.query, len(entries), len(m.picker.options)), width)) + "\n")
	}
	if feedback, isErr := m.picker.feedback(); feedback != "" {
		style := m.st.dim
		if isErr {
			style = m.st.err
		}
		sb.WriteString(style.Render(fitWidth(feedback, width)) + "\n")
	}
	if moreAbove {
		sb.WriteString(m.st.dim.Render(fmt.Sprintf("  ↑ %d more", start)) + "\n")
	}
	if len(entries) == 0 && m.picker.query != "" {
		sb.WriteString(m.st.dim.Render("  no matches") + "\n")
	}
	maxLabel := width - 2
	if maxLabel < 1 {
		maxLabel = 1
	}
	for i := start; i < end; i++ {
		opt := fitWidth(entries[i].label, maxLabel)
		if i == m.picker.cursor {
			sb.WriteString(m.st.select_.Render("> ") + m.st.select_.Render(opt) + "\n")
			continue
		}
		sb.WriteString("  " + opt + "\n")
	}
	if moreBelow {
		sb.WriteString(m.st.dim.Render(fmt.Sprintf("  ↓ %d more", len(entries)-end)) + "\n")
	}
	footer := m.picker.footer
	if footer == "" {
		footer = pickerSelectFooter
	}
	sb.WriteString(m.footerLine(strings.Split(footer, "  ")))
	return sb.String()
}
