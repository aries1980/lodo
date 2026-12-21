package tui

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/resolve"
)

func assertNoRawControlExceptNewline(t *testing.T, text string) {
	t.Helper()
	for _, r := range text {
		if r != '\n' && unicode.IsControl(r) {
			t.Fatalf("output contains raw control %U: %q", r, text)
		}
	}
}

func TestTUIListEscapesControlsBeforeRenderingAndMeasuring(t *testing.T) {
	baselineData := listTestData()
	maliciousData := listTestData()
	maliciousData.Tasks = append([]model.Task(nil), maliciousData.Tasks...)
	maliciousData.Tasks[0].Text = "**Alpha**\x1b[2J\r\nInjected\tTask — café 🚀"
	maliciousData.PageOf = map[string]string{}
	for k, v := range listTestData().PageOf {
		maliciousData.PageOf[k] = v
	}
	maliciousData.PageOf["t1"] = "Work\x1b[31m\nInjectedPage"
	maliciousData.GraphOf = map[string]string{}
	for k, v := range listTestData().GraphOf {
		maliciousData.GraphOf[k] = v
	}
	maliciousData.GraphOf["t1"] = "work\nInjectedGraph"
	maliciousData.Tasks[0].Graph = "work\nInjectedGraph"

	baseline := modelForTest(context.Background(), baselineData, nil)
	next, _ := baseline.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	baseline = next.(Model)

	malicious := modelForTest(context.Background(), maliciousData, nil)
	next, _ = malicious.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	malicious = next.(Model)

	view := malicious.View().Content
	for _, raw := range []string{"\x1b[2J", "\x1b[31m", "\r", "\t"} {
		if strings.Contains(view, raw) {
			t.Fatalf("list view contains raw %q:\n%s", raw, view)
		}
	}
	for _, want := range []string{`\x1b[2J`, `\nInjected`, `Work\x1b[31`, "café 🚀", "**Alpha**"} {
		if !strings.Contains(view, want) {
			t.Fatalf("list view missing escaped/unicode value %q:\n%s", want, view)
		}
	}
	if got, want := strings.Count(malicious.table.View(), "\n"), strings.Count(baseline.table.View(), "\n"); got != want {
		t.Fatalf("table row lines = %d, baseline %d; control characters added rows:\n%s", got, want, malicious.table.View())
	}
	if strings.Contains(view, "\nInjectedPage") {
		t.Fatalf("control newline added a page row:\n%s", view)
	}
	if maliciousData.Tasks[0].Text != "**Alpha**\x1b[2J\r\nInjected\tTask — café 🚀" {
		t.Fatal("rendering mutated the stored task text")
	}
}

func TestTUIViewEscapesControlsButKeepsAuthoredMarkdown(t *testing.T) {
	data := editOriginTestData()
	content := "TODO **bold** `code` [[link]] — café 🚀\x1b[2J\r\nduration:: 30m\n\tnote\rreturn"
	data.Blocks["task-1"] = &graph.Block{UUID: "task-1", Content: content}
	data.Tasks[0].Text = "View\nTask\x1b[2J café 🚀"
	data.Tasks[0].Graph = "work\nInjectedGraph"
	data.PageOf["task-1"] = "Page\nInjectedPage"
	data.GraphOf["task-1"] = "work\nInjectedGraph"
	data.Provenance = map[string]resolve.TaskProvenance{
		"task-1": {TaskID: "task-1", Properties: []resolve.PropertyProvenance{{
			Property: "owner", Value: "val\x1b[2J\nInjectedValue", Source: "page", SourceID: "id\t1", Inherited: true,
		}}},
	}
	m := modelForTest(context.Background(), data, nil)
	m.state = stateView
	m.selectedID = "task-1"
	m.refreshTaskView()
	view := m.viewContent()

	assertNoRawControlExceptNewline(t, view)
	for _, want := range []string{"**bold**", "`code`", "[[link]]", "café 🚀", `\x1b[2J`, `\r`, `\t`, `\nInjectedPage`} {
		if !strings.Contains(view, want) {
			t.Fatalf("view output missing %q:\n%s", want, view)
		}
	}
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	expanded := next.(Model).viewContent()
	assertNoRawControlExceptNewline(t, expanded)
	for _, want := range []string{`\nInjectedValue`, `\x1b[2J`, `id\t1`} {
		if !strings.Contains(expanded, want) {
			t.Fatalf("expanded properties output missing escaped value %q:\n%s", want, expanded)
		}
	}
	if data.Blocks["task-1"].Content != content {
		t.Fatal("view mutated stored block content")
	}
	if data.Tasks[0].Text != "View\nTask\x1b[2J café 🚀" {
		t.Fatal("view mutated stored task text")
	}
}

func TestTUIStatusAndDeleteConfirmationStayOneLinePerRow(t *testing.T) {
	m := modelForTest(context.Background(), listTestData(), nil)
	m.status = "failed\x1b[2J\r\nInjectedStatus"
	status := m.statusLine()
	assertNoRawControlExceptNewline(t, status)
	if strings.Contains(status, "\n") || !strings.Contains(status, `\x1b[2J\r\nInjectedStatus`) {
		t.Fatalf("status line not constrained to one line: %q", status)
	}

	m.state = stateDeleteConfirm
	m.deleteID = "t1"
	m.deleteScope = deleteScope{
		ID:            "t1",
		Source:        "work\x1b[2J",
		Page:          "Work\nInjectedPage",
		Title:         "Task\nInjectedTitle",
		TaskCount:     1,
		UnknownImpact: true,
		UnknownReason: "unknown\r\nInjectedReason",
		Descendants: []deleteDescendant{{
			ID: "child-1", Title: "Child\x1b[31m\npriority:: A", IsTask: true, Depth: 1,
		}},
		BrokenRefs: []resolve.Issue{{
			Kind: resolve.IssueUnknownDependency, Context: "ctx\nInjectedRef", Detail: "detail\x1b[2J",
		}},
	}
	view := m.viewContent()
	assertNoRawControlExceptNewline(t, view)
	for _, line := range strings.Split(view, "\n") {
		if strings.HasPrefix(line, "Injected") || strings.HasPrefix(line, "priority::") {
			t.Fatalf("control characters added a row:\n%s", view)
		}
	}
	for _, want := range []string{`\x1b[2J`, `\nInjectedPage`, `\nInjectedReason`, `\npriority:: A`, `\nInjectedRef`} {
		if !strings.Contains(view, want) {
			t.Fatalf("delete confirmation missing escaped value %q:\n%s", want, view)
		}
	}
}

func TestTUIPasteAndEditorHintsCannotAddRowsOrDraftProperties(t *testing.T) {
	client := &modelTestClient{}
	m := pagePickerTestModel(t, client)
	m.data.TimeMaps = []model.TimeMap{{Slug: "deep\nwork"}, {Slug: "next\x1b[31m"}}
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		return "", nil
	}
	next, _ := m.Update(tea.PasteMsg{Content: "Work\npriority:: A\r\n\x1b[31m"})
	m = next.(Model)
	if strings.ContainsFunc(m.picker.query, unicode.IsControl) {
		t.Fatalf("pasted picker query still has controls: %q", m.picker.query)
	}
	pickerView := m.viewContent()
	assertNoRawControlExceptNewline(t, pickerView)
	for _, line := range strings.Split(pickerView, "\n") {
		if strings.HasPrefix(line, "priority::") {
			t.Fatalf("pasted newline added a picker row:\n%s", pickerView)
		}
	}
	if !strings.Contains(pickerView, `\npriority:: A`) {
		t.Fatalf("pasted controls not escaped visibly:\n%s", pickerView)
	}

	var got editorRequest
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		got = req
		return "", nil
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	entered := next.(Model)
	if entered.state != stateList || !entered.creating {
		t.Fatalf("enter did not open new-task editor: state=%v creating=%v", entered.state, entered.creating)
	}
	if strings.ContainsFunc(entered.newPage, unicode.IsControl) {
		t.Fatalf("new page name still has controls: %q", entered.newPage)
	}
	if strings.ContainsFunc(got.target, unicode.IsControl) || !strings.Contains(got.target, `\npriority:: A`) {
		t.Fatalf("editor target metadata not constrained to one line: %q", got.target)
	}
	for _, slug := range got.timeMaps {
		if strings.ContainsFunc(slug, unicode.IsControl) {
			t.Fatalf("time-map hint metadata has controls: %q", slug)
		}
	}

	path, _ := editorCmdFor(editorRequest{
		content:  newItemTemplate,
		create:   true,
		target:   "Work\npriority:: A / Page\x1b[2J",
		timeMaps: []string{"deep\nwork", "next\r\npriority:: B"},
	})
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(path)
	text := string(raw)
	assertNoRawControlExceptNewline(t, text)
	if !reflect.DeepEqual(parsePropLines(text), parsePropLines(newItemTemplate)) {
		t.Fatalf("editor hint metadata injected draft properties:\n%s", text)
	}
	if cleanNewContent(text) != cleanNewContent(newItemTemplate) {
		t.Fatalf("editor hint metadata leaked into clean content:\n%s", text)
	}
	if !strings.Contains(text, `# lodo-tui: new task in Work\npriority:: A / Page\x1b[2J`) ||
		!strings.Contains(text, `# lodo-tui: time maps: deep\nwork, next\r\npriority:: B`) {
		t.Fatalf("editor hint metadata not escaped on one line:\n%s", text)
	}
}

func TestTUIListFilterPasteStaysOneLine(t *testing.T) {
	m := modelForTest(context.Background(), listTestData(), nil)
	next, _ := m.Update(runeKey('/'))
	m = next.(Model)
	next, _ = m.Update(tea.PasteMsg{Content: "Alpha\nInjected\x1b[2J"})
	m = next.(Model)
	if strings.ContainsFunc(m.listFilter, unicode.IsControl) {
		t.Fatalf("pasted filter still has controls: %q", m.listFilter)
	}
	view := m.View().Content
	if strings.Contains(view, "\x1b[2J") {
		t.Fatalf("pasted filter emitted raw control sequence:\n%s", view)
	}
	for _, line := range strings.Split(view, "\n") {
		if strings.HasPrefix(line, "Injected") {
			t.Fatalf("pasted newline added a filter row:\n%s", view)
		}
	}
	if !strings.Contains(view, `/Alpha\nInjected\x1b[2J`) {
		t.Fatalf("filter header missing escaped paste:\n%s", view)
	}
}
