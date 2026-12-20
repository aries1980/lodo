package tui

import (
	"fmt"
	"strings"
)

type pickerState struct {
	title   string
	options []string
	values  []string
	cursor  int
	footer  string
}

func (p *pickerState) reset() {
	p.title = ""
	p.options = nil
	p.values = nil
	p.cursor = 0
	p.footer = ""
}

func (p *pickerState) set(title string, options, values []string, cursor int, footer string) {
	p.title = title
	p.options = options
	p.values = values
	p.cursor = cursor
	p.footer = footer
	p.clampCursor()
}

func (p *pickerState) clampCursor() {
	n := len(p.options)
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
}

func (p *pickerState) moveDown() {
	if p.cursor < len(p.options)-1 {
		p.cursor++
	}
}

func (p pickerState) selectedValue() (string, bool) {
	if len(p.values) == 0 {
		return "", false
	}
	p.clampCursor()
	if p.cursor < 0 || p.cursor >= len(p.values) {
		return "", false
	}
	return p.values[p.cursor], true
}

func (m Model) pickWindow() (start, end int, moreAbove, moreBelow bool) {
	n := len(m.picker.options)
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
	height := m.height
	if height <= 0 {
		height = 24
	}
	avail := height - 2
	if avail < 1 {
		avail = 1
	}
	if n <= avail {
		return 0, n, false, false
	}
	indicatorLines := 0
	if avail >= 3 {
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
	return start, end, start > 0, end < n
}

func (m Model) pickerView() string {
	start, end, moreAbove, moreBelow := m.pickWindow()
	var sb strings.Builder
	sb.WriteString(m.st.title.Render(m.picker.title) + "\n")
	if moreAbove {
		sb.WriteString(m.st.dim.Render(fmt.Sprintf("  ↑ %d more", start)) + "\n")
	}
	for i := start; i < end; i++ {
		opt := m.picker.options[i]
		if i == m.picker.cursor {
			sb.WriteString(m.st.select_.Render("> ") + m.st.select_.Render(opt) + "\n")
			continue
		}
		sb.WriteString("  " + opt + "\n")
	}
	if moreBelow {
		sb.WriteString(m.st.dim.Render(fmt.Sprintf("  ↓ %d more", len(m.picker.options)-end)) + "\n")
	}
	footer := m.picker.footer
	if footer == "" {
		footer = "enter: select  esc: back  q: quit"
	}
	sb.WriteString(m.st.dim.Render(footer))
	return sb.String()
}
