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
	literal      bool
	creatable    bool
	timeMapsPage string
}

const (
	pickerSelectFooter   = "select"
	pickerApplyFooter    = "apply"
	pickerDestPageFooter = "destination"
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
	p.literal = false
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
	p.literal = false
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

func (m Model) pickerFixedLines(entries []pickerEntry) []string {
	width := m.lineWidth()
	lines := []string{m.st.title.Render(fitWidth(m.picker.title, width))}
	if crumb := m.pickerBreadcrumb(); crumb != "" {
		lines = append(lines, m.st.dim.Render(fitWidth(crumb, width)))
	}
	if m.picker.query != "" || m.picker.literal {
		label := "Filter"
		if m.picker.literal {
			label = "Filter (literal)"
		}
		lines = append(lines, m.st.dim.Render(fitWidth(fmt.Sprintf("%s: %s  (%d of %d)", label, m.picker.query, len(entries), len(m.picker.options)), width)))
	}
	if feedback, isErr := m.picker.feedback(); feedback != "" {
		style := m.st.dim
		if isErr {
			style = m.st.err
		}
		lines = append(lines, style.Render(fitWidth(feedback, width)))
	}
	if len(entries) == 0 && m.picker.query != "" {
		lines = append(lines, m.st.dim.Render(fitWidth("  no matches", width)))
	}
	return lines
}

func (m Model) pickWindowFor(entries []pickerEntry) (start, end int, moreAbove, moreBelow bool, available int, ok bool) {
	n := len(entries)
	fixed := m.pickerFixedLines(entries)
	footer := m.actionsFooter()
	available = m.terminalHeight() - len(fixed) - textLineCount(footer)
	if available < 0 {
		return 0, 0, false, false, available, false
	}
	if n == 0 {
		return 0, 0, false, false, available, true
	}
	if available < 1 {
		return 0, 0, false, false, available, false
	}
	cursor := m.picker.cursor
	if cursor < 0 {
		cursor = 0
	}
	if cursor >= n {
		cursor = n - 1
	}
	if n <= available {
		return 0, n, false, false, available, true
	}
	canIndicate := available >= 3
	indicatorLines := 0
	if canIndicate {
		indicatorLines = 2
	}
	win := available - indicatorLines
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
		return start, end, false, false, available, true
	}
	return start, end, start > 0, end < n, available, true
}

func (m Model) pickerWindowSize() int {
	entries := m.picker.filtered()
	start, end, _, _, _, _ := m.pickWindowFor(entries)
	if end > start {
		return end - start
	}
	return 1
}

func (m Model) pickerView() string {
	entries := m.picker.filtered()
	width := m.lineWidth()
	start, end, moreAbove, moreBelow, _, ok := m.pickWindowFor(entries)
	lines := m.pickerFixedLines(entries)
	footer := m.actionsFooter()
	if !ok {
		required := len(lines) + textLineCount(footer) + 1
		return m.resizePromptView(fmt.Sprintf("Need %d rows; have %d", required, m.terminalHeight()), "esc: back")
	}
	if moreAbove {
		lines = append(lines, m.st.dim.Render(fitWidth(fmt.Sprintf("  ↑ %d more", start), width)))
	}
	prefixWidth := 0
	if width >= 2 {
		prefixWidth = 2
	}
	maxLabel := width - prefixWidth
	if maxLabel < 1 {
		maxLabel = 1
	}
	for i := start; i < end; i++ {
		opt := fitWidth(entries[i].label, maxLabel)
		if i == m.picker.cursor {
			if prefixWidth > 0 {
				lines = append(lines, m.st.select_.Render("> ")+m.st.select_.Render(opt))
			} else {
				lines = append(lines, m.st.select_.Render(opt))
			}
			continue
		}
		if prefixWidth > 0 {
			lines = append(lines, "  "+opt)
		} else {
			lines = append(lines, opt)
		}
	}
	if moreBelow {
		lines = append(lines, m.st.dim.Render(fitWidth(fmt.Sprintf("  ↓ %d more", len(entries)-end), width)))
	}
	lines = append(lines, footer)
	return strings.Join(lines, "\n")
}
