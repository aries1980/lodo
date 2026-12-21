package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/resolve"
	tasksqlite "github.com/aries1980/lodo/internal/sqlite"
)

func resizeAndFit(t *testing.T, m Model, width, height int) Model {
	t.Helper()
	next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	m = next.(Model)
	assertViewFits(t, m.View().Content, width, height)
	return m
}

func modelKeyPress(t *testing.T, m Model, msg tea.KeyPressMsg) (Model, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(msg)
	return next.(Model), cmd
}

func expandedPropertyData() Data {
	deadline := model.CivilDate{Year: 2026, Month: 12, Day: 31}
	planStart := model.CivilDate{Year: 2026, Month: 12, Day: 20}
	planEnd := model.CivilDate{Year: 2026, Month: 12, Day: 24}
	pin := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	content := "TODO Plan release\nduration:: 45m\n" + strings.Repeat("body line for scrolling\n", 30)
	data := testData()
	data.Tasks = []model.Task{{
		ID: "task-1", Text: "Plan release", Graph: "work", Duration: 45 * time.Minute,
		TimeMaps: []string{"deep-work", "focus"}, Priority: model.PriorityA,
		Deadline: &deadline, PlanStart: &planStart, PlanEnd: &planEnd, Pin: &pin,
		Depends: []string{"dep-a", "dep-b"},
	}}
	data.PageOf = map[string]string{"task-1": "2026-12-01"}
	data.GraphOf = map[string]string{"task-1": "work"}
	data.Blocks = map[string]*graph.Block{
		"task-1": {UUID: "task-1", Content: content},
	}
	props := []resolve.PropertyProvenance{
		{Property: "time-map", Value: "deep-work, focus", Source: "page", SourceID: "2026-12-01", Inherited: true},
		{Property: "priority", Value: "A", Source: "ancestor", SourceID: "parent-1", Inherited: true},
		{Property: "plan-start", Value: "2026-12-20", Source: "page", SourceID: "2026-12-01", Inherited: true},
		{Property: "plan-end", Value: "2026-12-24", Source: "ancestor", SourceID: "parent-2", Inherited: true},
	}
	for i := 0; i < 18; i++ {
		props = append(props, resolve.PropertyProvenance{
			Property: "extra-" + string(rune('a'+i)), Value: "value-" + string(rune('a'+i)),
			Source: "page", SourceID: "2026-12-01", Inherited: true,
		})
	}
	data.Provenance = map[string]resolve.TaskProvenance{
		"task-1": {TaskID: "task-1", Properties: props},
	}
	return data
}

func TestViewCompactSummaryAndTabExpandedPropertiesFitHeight(t *testing.T) {
	data := expandedPropertyData()
	m := modelForTest(context.Background(), data, nil)
	m = resizeAndFit(t, m, 100, 12)
	m, _ = modelKeyPress(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.state != stateView {
		t.Fatalf("state after enter = %v, want view", m.state)
	}
	compact := m.View().Content
	assertViewFits(t, compact, 100, 12)
	for _, want := range []string{"duration: 45m", "time-map: deep-work, focus", "priority: A", "deadline: 2026-12-31"} {
		if !strings.Contains(compact, want) {
			t.Fatalf("compact summary missing %q:\n%s", want, compact)
		}
	}
	if strings.Contains(compact, "plan-start:") {
		t.Fatalf("compact summary unexpectedly expanded:\n%s", compact)
	}
	if !strings.Contains(compact, "tab: properties") && !strings.Contains(compact, "Tab") {
		t.Fatalf("view footer does not advertise Tab properties:\n%s", compact)
	}

	m, _ = modelKeyPress(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	expanded := m.View().Content
	assertViewFits(t, expanded, 100, 12)
	for _, want := range []string{
		"plan-start: 2026-12-20",
		"plan-end: 2026-12-24",
		"pin: 2026-12-22 09:00",
		"deadline: 2026-12-31",
		"depends: dep-a, dep-b",
	} {
		if !strings.Contains(expanded, want) {
			t.Fatalf("expanded properties missing %q:\n%s", want, expanded)
		}
	}
	// The inherited list is longer than the viewport; scrolling must reveal it without overflow.
	m, _ = modelKeyPress(t, m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	if !strings.Contains(m.View().Content, "inherited page 2026-12-01") {
		t.Fatalf("scrolled expanded properties missing inherited source:\n%s", m.View().Content)
	}
	for i := 0; i < 20; i++ {
		m, _ = modelKeyPress(t, m, tea.KeyPressMsg{Code: tea.KeyPgDown})
		assertViewFits(t, m.View().Content, 100, 12)
	}
	if bottom := m.View().Content; !strings.Contains(bottom, "extra-r: value-r (inherited page 2026-12-01)") {
		t.Fatalf("scrolled expanded properties missing last inherited field:\n%s", bottom)
	}

	m, _ = modelKeyPress(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	if strings.Contains(m.View().Content, "plan-start: 2026-12-20") {
		t.Fatalf("Tab did not return to block content:\n%s", m.View().Content)
	}
	if !strings.Contains(m.View().Content, "body line for scrolling") {
		t.Fatalf("Tab did not restore block content:\n%s", m.View().Content)
	}
}

func TestContainerMarkedInListViewAndProperties(t *testing.T) {
	data := listTestData()
	data.Tasks = []model.Task{
		{ID: "t1", Text: "Release project", Graph: "work", Duration: 30 * time.Minute, Container: true},
		{ID: "t2", Text: "Child task", Graph: "work", Duration: 30 * time.Minute},
	}
	data.PageOf = map[string]string{"t1": "Work", "t2": "Work"}
	data.GraphOf = map[string]string{"t1": "work", "t2": "work"}
	data.Blocks["t1"].Content = "TODO Release project\nduration:: 30m"
	data.Blocks["t2"].Content = "TODO Child task\nduration:: 30m"
	m := modelForTest(context.Background(), data, nil)
	m = resizeAndFit(t, m, 120, 24)
	listView := m.View().Content
	if !strings.Contains(listView, "[container]") || !strings.Contains(listView, "Release project") {
		t.Fatalf("list does not visibly mark container:\n%s", listView)
	}
	m, _ = modelKeyPress(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if view := m.View().Content; !strings.Contains(view, "[container]") {
		t.Fatalf("view header does not visibly mark container:\n%s", view)
	}
	m, _ = modelKeyPress(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	if props := m.View().Content; !strings.Contains(props, "container: yes") {
		t.Fatalf("expanded properties do not mark container:\n%s", props)
	}
}

func TestConfirmationRequiresResizeBeforeAccepting(t *testing.T) {
	t.Run("complete", func(t *testing.T) {
		updates := 0
		data := actionTestData(func(context.Context, string, string) error {
			updates++
			return nil
		}, nil)
		m := modelForTest(context.Background(), data, nil)
		m = resizeAndFit(t, m, 20, 6)
		m, _ = modelKeyPress(t, m, runeKey('c'))
		if m.state != stateCompleteConfirm {
			t.Fatalf("state = %v, want complete confirmation", m.state)
		}
		small := m.View().Content
		assertViewFits(t, small, 20, 6)
		if !strings.Contains(strings.ToLower(small), "resize") {
			t.Fatalf("small confirmation does not ask to resize:\n%s", small)
		}
		if !strings.Contains(small, "esc") {
			t.Fatalf("small confirmation lost cancel action:\n%s", small)
		}
		m, cmd := modelKeyPress(t, m, runeKey('y'))
		if cmd != nil || m.state != stateCompleteConfirm || updates != 0 {
			t.Fatalf("small confirmation accepted: cmd=%v state=%v updates=%d", cmd != nil, m.state, updates)
		}
		if next := resizeAndFit(t, m, 80, 24); next.state != stateCompleteConfirm {
			t.Fatalf("resize lost confirmation state: %v", next.state)
		} else {
			m = next
		}
		view := m.View().Content
		for _, want := range []string{"Complete task — confirmation", "Write the note", "y: complete", "esc/n: cancel"} {
			if !strings.Contains(view, want) {
				t.Fatalf("resized confirmation missing %q:\n%s", want, view)
			}
		}
		m, cmd = modelKeyPress(t, m, runeKey('y'))
		if cmd == nil || m.state != stateSaving {
			t.Fatalf("resized confirmation not accepted: state=%v cmd=%v", m.state, cmd != nil)
		}
	})
	t.Run("duplicate", func(t *testing.T) {
		workInput := newItemTestInput("work", "Inbox", "Time Maps")
		m, personal, work, appended := duplicateDraftModel(t, &workInput, tasksqlite.Backend)
		m = resizeAndFit(t, m, 20, 6)
		if m.state != stateDuplicateConfirm {
			t.Fatalf("state = %v, want duplicate confirmation", m.state)
		}
		small := m.View().Content
		assertViewFits(t, small, 20, 6)
		if !strings.Contains(strings.ToLower(small), "resize") {
			t.Fatalf("small duplicate confirmation does not ask to resize:\n%s", small)
		}
		m, cmd := modelKeyPress(t, m, runeKey('y'))
		if cmd != nil || m.state != stateDuplicateConfirm || personal.total() != 0 || work.total() != 0 || len(*appended) != 0 {
			t.Fatalf("small duplicate confirmation accepted: cmd=%v state=%v personal=%+v work=%+v", cmd != nil, m.state, *personal, *work)
		}
		m = resizeAndFit(t, m, 80, 24)
		m, cmd = modelKeyPress(t, m, runeKey('y'))
		if cmd == nil || m.state != stateSaving {
			t.Fatalf("resized duplicate confirmation not accepted: state=%v cmd=%v", m.state, cmd != nil)
		}
	})
	t.Run("delete tall consequence", func(t *testing.T) {
		modelWithTree := func(t *testing.T) (Model, *int) {
			t.Helper()
			tree := deleteScopeTree()
			for i := 0; i < 8; i++ {
				tree[0].Children = append(tree[0].Children, &graph.Block{
					UUID: "extra-child-" + string(rune('a'+i)), Content: "TODO Extra child " + string(rune('a'+i)) + "\nduration:: 10m", Marker: "TODO",
				})
			}
			deletes := 0
			client := &modelTestClient{delete: func(context.Context, string) error {
				deletes++
				return nil
			}}
			data := deleteScopeData("work", "logseq", client, "Projects", tree, []model.Task{
				{ID: deleteTargetID, Text: "Release project", Container: true},
			})
			m := modelForTest(context.Background(), data, nil)
			m = resizeAndFit(t, m, 40, 8)
			m, _ = modelKeyPress(t, m, runeKey('d'))
			if m.state != stateDeleteConfirm {
				t.Fatalf("state = %v, want delete confirmation", m.state)
			}
			return m, &deletes
		}
		m, deletes := modelWithTree(t)
		small := m.View().Content
		assertViewFits(t, small, 40, 8)
		if !strings.Contains(strings.ToLower(small), "resize") {
			t.Fatalf("oversized delete confirmation does not ask to resize:\n%s", small)
		}
		m, cmd := modelKeyPress(t, m, runeKey('y'))
		if cmd != nil || m.state != stateDeleteConfirm || *deletes != 0 {
			t.Fatalf("oversized delete confirmation accepted: cmd=%v state=%v deletes=%d", cmd != nil, m.state, *deletes)
		}
		m = resizeAndFit(t, m, 80, 30)
		view := m.View().Content
		for _, want := range []string{"Delete task — confirmation", "Release project", "10 tasks", "Extra child", "y: delete"} {
			if !strings.Contains(view, want) {
				t.Fatalf("resized delete confirmation missing %q:\n%s", want, view)
			}
		}
		m, cmd = modelKeyPress(t, m, runeKey('y'))
		if cmd == nil || m.state != stateSaving {
			t.Fatalf("resized delete confirmation not accepted: state=%v cmd=%v", m.state, cmd != nil)
		}
	})
}

func TestTwentyBySixKeepsListAndViewUsable(t *testing.T) {
	m := modelForTest(context.Background(), listTestData(), nil)
	m = resizeAndFit(t, m, 20, 6)
	view := m.View().Content
	assertViewFits(t, view, 20, 6)
	if !strings.Contains(view, "Alpha task") && !strings.Contains(view, "Alpha") {
		t.Fatalf("20x6 list lost selected row:\n%s", view)
	}
	m, _ = modelKeyPress(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
	_, id, ok := m.taskAtCursor()
	if !ok || id != "t2" {
		t.Fatalf("20x6 list selection after down = %q ok=%v, want t2", id, ok)
	}
	m, _ = modelKeyPress(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.state != stateView {
		t.Fatalf("20x6 enter left state %v", m.state)
	}
	view = m.View().Content
	assertViewFits(t, view, 20, 6)
	if !strings.Contains(view, "esc") && !strings.Contains(view, "back") {
		t.Fatalf("20x6 view lost back hint:\n%s", view)
	}
	m, _ = modelKeyPress(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.state != stateList {
		t.Fatalf("20x6 esc from view left state %v", m.state)
	}

	picker := pickerTestModel(t, "Inbox", "Projects", "Work")
	picker = resizeAndFit(t, picker, 20, 6)
	picker, _ = modelKeyPress(t, picker, runeKey('n'))
	pickerView := picker.View().Content
	assertViewFits(t, pickerView, 20, 6)
	if !strings.Contains(pickerView, "> Inbox") && !strings.Contains(pickerView, "> ") {
		t.Fatalf("20x6 picker lost selected entry:\n%s", pickerView)
	}
	picker, _ = modelKeyPress(t, picker, tea.KeyPressMsg{Code: tea.KeyEsc})
	if picker.state != stateList {
		t.Fatalf("20x6 picker esc left state %v", picker.state)
	}
}

func TestVerySmallScreensStayBounded(t *testing.T) {
	for _, size := range []struct{ width, height int }{{20, 6}, {20, 4}, {10, 2}} {
		m := modelForTest(context.Background(), listTestData(), nil)
		next, _ := m.Update(tea.WindowSizeMsg{Width: size.width, Height: size.height})
		m = next.(Model)
		view := m.View().Content
		assertViewFits(t, view, size.width, size.height)
		if size.height <= 4 {
			if !strings.Contains(strings.ToLower(view), "resize") && !strings.Contains(view, "esc") && !strings.Contains(view, "q") {
				t.Fatalf("%dx%d list view lacks bounded prompt/action:\n%s", size.width, size.height, view)
			}
		}
	}
}

func TestResizeWhileScrolledPreservesPosition(t *testing.T) {
	t.Run("view", func(t *testing.T) {
		data := testData()
		data.Tasks = []model.Task{{ID: "task-1", Text: "Long task", Duration: 30 * time.Minute}}
		data.PageOf = map[string]string{"task-1": "Inbox"}
		data.GraphOf = map[string]string{"task-1": "work"}
		data.Blocks["task-1"].Content = "TODO Long task\nduration:: 30m\n" + strings.Repeat("content line\n", 80)
		m := modelForTest(context.Background(), data, nil)
		m = resizeAndFit(t, m, 80, 12)
		m, _ = modelKeyPress(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
		for i := 0; i < 8; i++ {
			m, _ = modelKeyPress(t, m, runeKey('j'))
		}
		offset := m.viewport.YOffset()
		if offset == 0 {
			t.Fatal("view did not scroll before resize")
		}
		m = resizeAndFit(t, m, 80, 18)
		if got := m.viewport.YOffset(); got != offset {
			t.Fatalf("view resize to taller clamped offset %d, want %d", got, offset)
		}
		m = resizeAndFit(t, m, 80, 7)
		got := m.viewport.YOffset()
		if got == 0 || got > m.viewport.TotalLineCount() {
			t.Fatalf("view resize to shorter offset %d (total %d)", got, m.viewport.TotalLineCount())
		}
		if !strings.Contains(m.View().Content, "content line") {
			t.Fatalf("view lost content after resize:\n%s", m.View().Content)
		}
	})
	t.Run("expanded properties", func(t *testing.T) {
		data := expandedPropertyData()
		m := modelForTest(context.Background(), data, nil)
		m = resizeAndFit(t, m, 80, 10)
		m, _ = modelKeyPress(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
		m, _ = modelKeyPress(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
		for i := 0; i < 4; i++ {
			m, _ = modelKeyPress(t, m, runeKey('j'))
		}
		offset := m.viewport.YOffset()
		if offset == 0 {
			t.Fatal("expanded properties did not scroll before resize")
		}
		m = resizeAndFit(t, m, 80, 16)
		if got := m.viewport.YOffset(); got != offset {
			t.Fatalf("expanded resize to taller offset %d, want %d", got, offset)
		}
		m = resizeAndFit(t, m, 80, 8)
		if got := m.viewport.YOffset(); got == 0 {
			t.Fatal("expanded resize to shorter reset to top")
		}
	})
	t.Run("list", func(t *testing.T) {
		data := listTestData()
		for i := 0; i < 22; i++ {
			id := "extra-" + string(rune('a'+i))
			data.Tasks = append(data.Tasks, model.Task{
				ID: id, Text: "Extra task " + string(rune('a'+i)), Graph: "work",
				Duration: 15 * time.Minute, OutlineOrder: i + 10,
			})
			data.PageOf[id] = "Work"
			data.GraphOf[id] = "work"
			data.Blocks[id] = &graph.Block{UUID: id, Content: "TODO Extra\nduration:: 15m"}
		}
		m := modelForTest(context.Background(), data, nil)
		m = resizeAndFit(t, m, 80, 10)
		for i := 0; i < 16; i++ {
			m, _ = modelKeyPress(t, m, runeKey('j'))
		}
		_, id, _ := m.taskAtCursor()
		if id == "" {
			t.Fatal("no selection after scrolling list")
		}
		for _, size := range []struct{ width, height int }{{80, 6}, {80, 14}} {
			m = resizeAndFit(t, m, size.width, size.height)
			_, gotID, ok := m.taskAtCursor()
			if !ok || gotID != id {
				t.Fatalf("resize changed selection: got %q ok=%v want %q", gotID, ok, id)
			}
			found := false
			for _, line := range strings.Split(m.View().Content, "\n") {
				if strings.Contains(line, "Extra task") || strings.Contains(line, "Delta review") || strings.Contains(line, "Alpha") || strings.Contains(line, "Beta") || strings.Contains(line, "Gamma") || strings.Contains(line, "Epsilon") {
					if strings.Contains(line, "Extra task") {
						found = true
					}
				}
			}
			if !found {
				// Name the selected task explicitly from the row's text.
				_, id, _ := m.taskAtCursor()
				name := ""
				for _, task := range m.data.Tasks {
					if task.ID == id {
						name = task.Text
					}
				}
				if name != "" && !strings.Contains(m.View().Content, name) {
					t.Fatalf("selected row %q not visible after resize to %dx%d:\n%s", name, size.width, size.height, m.View().Content)
				}
			}
		}
	})
	t.Run("issues", func(t *testing.T) {
		data := listTestData()
		for i := 0; i < 30; i++ {
			data.Issues = append(data.Issues, resolve.Issue{
				Kind: resolve.IssueUnknownTimeMap, Context: "task", Detail: "detail line " + string(rune('a'+i%26)),
			})
		}
		m := modelForTest(context.Background(), data, nil)
		m = resizeAndFit(t, m, 60, 10)
		m, _ = modelKeyPress(t, m, runeKey('i'))
		if m.state != stateIssues {
			t.Fatalf("state = %v, want issues", m.state)
		}
		m, _ = modelKeyPress(t, m, tea.KeyPressMsg{Code: tea.KeyPgDown})
		offset := m.issuesViewport.YOffset()
		if offset == 0 {
			t.Fatal("issues view did not scroll")
		}
		m = resizeAndFit(t, m, 60, 16)
		if got := m.issuesViewport.YOffset(); got != offset {
			t.Fatalf("issues resize to taller offset %d, want %d", got, offset)
		}
		m = resizeAndFit(t, m, 60, 8)
		if m.issuesViewport.YOffset() == 0 {
			t.Fatal("issues resize to shorter reset to top")
		}
	})
}

func TestWideCombiningPropertiesAndSummaryFit(t *testing.T) {
	if got := fitWidth("👨‍👩‍👧‍👦abc", 4); lipgloss.Width(got) > 4 {
		t.Fatalf("fitWidth split wide emoji grapheme: %q width=%d", got, lipgloss.Width(got))
	}
	if got := fitWidth("e\u0301e\u0301e\u0301", 2); !strings.HasPrefix(got, "e\u0301") || !strings.HasSuffix(got, "…") {
		t.Fatalf("fitWidth split combining grapheme: %q", got)
	}
	data := expandedPropertyData()
	prov := data.Provenance["task-1"]
	prov.Properties = append(prov.Properties,
		resolve.PropertyProvenance{
			Property: "報告書e\u0301", Value: "你好世界👨‍👩‍👧‍👦e\u0301", Source: "page", SourceID: "頁面e\u0301", Inherited: true,
		})
	data.Provenance["task-1"] = prov
	m := modelForTest(context.Background(), data, nil)
	for _, size := range []struct{ width, height int }{{40, 10}, {20, 6}, {30, 8}} {
		m = resizeAndFit(t, m, size.width, size.height)
		if m.state != stateList {
			m, _ = modelKeyPress(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
		}
		m, _ = modelKeyPress(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
		if m.state == stateView {
			assertViewFits(t, m.View().Content, size.width, size.height)
			m, _ = modelKeyPress(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
			assertViewFits(t, m.View().Content, size.width, size.height)
			m, _ = modelKeyPress(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
			m, _ = modelKeyPress(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
		} else {
			// At 20x6 the list remains usable; if enter is unavailable, skip back to list.
			m = resizeAndFit(t, m, size.width, size.height)
		}
	}
}

func TestWrappedMetadataAndStatusBudgeted(t *testing.T) {
	data := testData()
	data.Tasks = []model.Task{{ID: "task-1", Text: "Write the note", Duration: 30 * time.Minute}}
	data.PageOf = map[string]string{"task-1": "Inbox"}
	data.GraphOf = map[string]string{"task-1": "work"}
	m := modelForTest(context.Background(), data, nil)
	m.state = stateSaveFailed
	m.creating = true
	m.newSource = strings.Repeat("source-name-", 2)
	m.newPage = strings.Repeat("page-name-", 2)
	m.status = strings.Repeat("long error detail ", 3)
	m = resizeAndFit(t, m, 30, 8)
	view := m.View().Content
	assertViewFits(t, view, 30, 8)
	lines := strings.Split(view, "\n")
	if len(lines) == 0 || !strings.Contains(lines[len(lines)-1], "help") && !strings.Contains(lines[len(lines)-1], "esc") && !strings.Contains(lines[len(lines)-1], "s:") {
		t.Fatalf("height budget hid footer hint:\n%s", view)
	}

	extreme := modelForTest(context.Background(), data, nil)
	extreme.state = stateSaveFailed
	extreme.creating = true
	extreme.newSource = strings.Repeat("source-name-", 4)
	extreme.newPage = strings.Repeat("page-name-", 4)
	extreme.status = strings.Repeat("long error detail ", 20)
	extreme = resizeAndFit(t, extreme, 30, 8)
	extremeView := extreme.View().Content
	assertViewFits(t, extremeView, 30, 8)
	if !strings.Contains(strings.ToLower(extremeView), "resize") {
		t.Fatalf("overlong metadata screen did not show bounded resize prompt:\n%s", extremeView)
	}

	invalid := modelForTest(context.Background(), data, nil)
	invalid.state = stateInvalid
	invalid.creating = true
	invalid.newSource = strings.Repeat("source-name-", 3)
	invalid.newPage = strings.Repeat("page-name-", 3)
	invalid.editedContent = strings.Repeat("draft issue line\n", 20)
	invalid.issues = []resolve.Issue{{Kind: resolve.IssueBadProperty, Context: "block", Detail: strings.Repeat("issue detail ", 15)}}
	invalid.viewport.SetContent(Highlight(invalid.editedContent, invalid.th) + "\n\n" + issuesText(invalid.issues, invalid.st))
	invalid = resizeAndFit(t, invalid, 30, 8)
	assertViewFits(t, invalid.View().Content, 30, 8)
}
