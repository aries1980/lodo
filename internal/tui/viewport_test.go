package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func assertViewFits(t *testing.T, view string, width, height int) {
	t.Helper()
	lines := strings.Split(view, "\n")
	if len(lines) > height {
		t.Fatalf("view has %d lines, want <= %d:\n%s", len(lines), height, view)
	}
	for _, line := range lines {
		if w := lipgloss.Width(line); w > width {
			t.Fatalf("view line width %d > %d: %q", w, width, line)
		}
	}
}

func TestPrimaryViewsFitAtMockupTerminalSizes(t *testing.T) {
	for _, size := range []struct {
		width, height int
	}{
		{80, 24},
		{40, 10},
	} {
		t.Run(fmt.Sprintf("%dx%d", size.width, size.height), func(t *testing.T) {
			data := listTestData()
			m := modelForTest(context.Background(), data, nil)
			next, _ := m.Update(tea.WindowSizeMsg{Width: size.width, Height: size.height})
			m = next.(Model)
			assertViewFits(t, m.View().Content, size.width, size.height)

			next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			view := next.(Model)
			assertViewFits(t, view.View().Content, size.width, size.height)

			next, _ = view.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
			m = next.(Model)
			next, _ = m.Update(runeKey('?'))
			assertViewFits(t, next.(Model).View().Content, size.width, size.height)
		})
	}
}

func TestConflictViewClipsLongDraftAndScrolls(t *testing.T) {
	data := editOriginTestData()
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 40, Height: 8})
	draft := "TODO View task\nduration:: 45m\n" + strings.Repeat("draft line with enough words to wrap narrow terminal\n", 6)
	remote := strings.Repeat("remote line with enough words to wrap narrow terminal\n", 6) + "REMOTE_MARKER"
	next, _ = next.(Model).Update(staleWriteMsg{
		id:      "task-1",
		content: draft,
		loaded:  data.Blocks["task-1"].Content,
		remote:  remote,
		found:   true,
	})
	conflict := next.(Model)
	view := conflict.View().Content
	assertViewFits(t, view, 40, 8)
	for _, want := range []string{"Remote content changed", "Draft:", "draft line"} {
		if !strings.Contains(view, want) {
			t.Fatalf("conflict view missing %q:\n%s", want, view)
		}
	}
	if conflict.conflictViewport.YOffset() != 0 {
		t.Fatalf("conflict viewport initial offset = %d, want 0", conflict.conflictViewport.YOffset())
	}
	before := view
	next, _ = conflict.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	scrolled := next.(Model)
	if scrolled.state != stateConflict || scrolled.conflictViewport.YOffset() == 0 {
		t.Fatalf("pgdown did not scroll conflict: state=%v offset=%d", scrolled.state, scrolled.conflictViewport.YOffset())
	}
	if scrolled.View().Content == before {
		t.Fatal("conflict view content did not change after scroll")
	}
	for i := 0; i < 100; i++ {
		next, _ = next.(Model).Update(runeKey('j'))
	}
	bottom := next.(Model).View().Content
	assertViewFits(t, bottom, 40, 8)
	if !strings.Contains(bottom, "REMOTE_MARKER") {
		t.Fatalf("scrolled conflict view missing remote tail:\n%s", bottom)
	}
}

func TestConflictAndHelpViewsNeverOverflowVeryShortTerminals(t *testing.T) {
	for _, height := range []int{1, 2, 3, 4, 5, 6} {
		t.Run(fmt.Sprintf("height %d", height), func(t *testing.T) {
			data := editOriginTestData()
			m := modelForTest(context.Background(), data, nil)
			next, _ := m.Update(tea.WindowSizeMsg{Width: 20, Height: height})
			m = next.(Model)
			next, _ = m.Update(runeKey('?'))
			assertViewFits(t, next.(Model).View().Content, 20, height)

			longDraft := "TODO View task\nduration:: 45m\n" + strings.Repeat("draft words ", 8)
			longRemote := strings.Repeat("remote words ", 8)
			next, _ = m.Update(staleWriteMsg{
				id:      "task-1",
				content: longDraft,
				loaded:  data.Blocks["task-1"].Content,
				remote:  longRemote,
				found:   true,
			})
			assertViewFits(t, next.(Model).View().Content, 20, height)
		})
	}
}

func TestHelpViewClipsAndScrollsInShortTerminal(t *testing.T) {
	m := modelForTest(context.Background(), listTestData(), nil)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 30, Height: 8})
	m = next.(Model)
	next, _ = m.Update(runeKey('?'))
	m = next.(Model)
	if !m.helpOpen {
		t.Fatal("? did not open help")
	}
	view := m.View().Content
	assertViewFits(t, view, 30, 8)
	if !strings.Contains(view, "Help — Tasks") || !strings.Contains(view, "?: close") {
		t.Fatalf("help view missing title/footer:\n%s", view)
	}
	before := view
	next, _ = m.Update(runeKey('j'))
	m = next.(Model)
	if !m.helpOpen {
		t.Fatal("j closed help instead of scrolling")
	}
	if m.helpViewport.YOffset() == 0 || m.View().Content == before {
		t.Fatalf("j did not scroll help: offset=%d", m.helpViewport.YOffset())
	}
	assertViewFits(t, m.View().Content, 30, 8)
	next, _ = m.Update(runeKey('G'))
	m = next.(Model)
	bottom := m.View().Content
	assertViewFits(t, bottom, 30, 8)
	if !strings.Contains(bottom, "?: help") {
		t.Fatalf("help bottom missing final lines:\n%s", bottom)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	if m.helpOpen {
		t.Fatal("esc did not close help")
	}
	next, _ = m.Update(runeKey('?'))
	next, _ = next.(Model).Update(runeKey('x'))
	if next.(Model).helpOpen {
		t.Fatal("other key did not close help")
	}
}
