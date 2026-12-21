package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/keep"
	"github.com/aries1980/lodo/internal/logseq"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
	tasksqlite "github.com/aries1980/lodo/internal/sqlite"
)

func editValidationData(backend, marker, content string, props map[string]any) Data {
	d := testData()
	task := &logseq.Block{
		UUID:       "task-1",
		Content:    content,
		Marker:     marker,
		Properties: props,
	}
	input := d.Inputs[""]
	input.Trees["2026-01-01"] = []*logseq.Block{task}
	d.Inputs[""] = input
	d.Blocks = map[string]*logseq.Block{"task-1": task}
	d.PageOf = map[string]string{"task-1": "2026-01-01"}
	d.GraphOf = map[string]string{"task-1": ""}
	d.Sources = []run.Source{{Name: "", Backend: backend, Client: &modelTestClient{}}}
	d.Tasks = []model.Task{{ID: "task-1", Text: "Write the note", Duration: 30 * time.Minute}}
	return d
}

func hasValidationIssueContaining(issues []resolve.Issue, substrings ...string) bool {
	for _, issue := range issues {
		detail := issue.Kind + " " + issue.Context + " " + issue.Detail
		ok := true
		for _, want := range substrings {
			if !strings.Contains(detail, want) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func TestDuplicateSchedulingPropertiesBlocked(t *testing.T) {
	tests := []struct {
		name    string
		content string
		key     string
	}{
		{
			name:    "duplicate durations",
			content: "TODO Write the note\nduration:: 30m\nduration:: 45m",
			key:     "duration",
		},
		{
			name:    "duplicate durations different case",
			content: "TODO Write the note\nDuration:: 30m\nduration:: 45m",
			key:     "duration",
		},
		{
			name:    "duplicate time-map camel case",
			content: "TODO Write the note\nduration:: 30m\ntime-map:: deep-work\ntimeMap:: weekends",
			key:     "time-map",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := editValidationData("", "TODO", "TODO Write the note\nduration:: 30m", nil)
			_, issues, ok := ValidateEdited(&d, "task-1", tt.content)
			if ok || len(issues) == 0 {
				t.Fatalf("ValidateEdited duplicate = ok=%v issues=%+v, want blocked", ok, issues)
			}
			if !hasValidationIssueContaining(issues, "duplicate", tt.key) {
				t.Fatalf("ValidateEdited duplicate issues = %+v, want duplicate %s issue", issues, tt.key)
			}
			if issues[0].Kind != resolve.IssueBadProperty {
				t.Fatalf("duplicate issue kind = %q, want %q", issues[0].Kind, resolve.IssueBadProperty)
			}

			newData := testData()
			_, newIssues, newOK := ValidateNew(&newData, "", "2026-01-01", tt.content)
			if newOK || len(newIssues) == 0 {
				t.Fatalf("ValidateNew duplicate = ok=%v issues=%+v, want blocked", newOK, newIssues)
			}
			if !hasValidationIssueContaining(newIssues, "duplicate", tt.key) {
				t.Fatalf("ValidateNew duplicate issues = %+v, want duplicate %s issue", newIssues, tt.key)
			}
		})
	}
}

func TestDuplicateUnknownCustomFieldsRemainAdvisory(t *testing.T) {
	d := editValidationData("", "TODO", "TODO Write the note\nduration:: 30m", nil)
	task, issues, ok := ValidateEdited(&d, "task-1", "TODO Write the note\nduration:: 30m\ncustom:: one\ncustom:: two")
	if !ok || len(issues) != 0 || task.Duration != 30*time.Minute {
		t.Fatalf("unknown custom fields blocked edit: task=%+v issues=%+v ok=%v", task, issues, ok)
	}
}

func TestMisplacedMarkersRejected(t *testing.T) {
	tests := []struct {
		name       string
		content    string
		newBlocked bool
	}{
		{name: "after property", content: "duration:: 30m\nTODO Write the note", newBlocked: true},
		{name: "after blank line", content: "\nTODO Write the note\nduration:: 30m"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := editValidationData("", "TODO", "TODO Write the note\nduration:: 30m", nil)
			_, issues, ok := ValidateEdited(&d, "task-1", tt.content)
			if ok || len(issues) == 0 {
				t.Fatalf("ValidateEdited misplaced marker = ok=%v issues=%+v, want blocked", ok, issues)
			}
			if !hasValidationIssueContaining(issues, "first line") {
				t.Fatalf("ValidateEdited misplaced marker issues = %+v, want first-line guidance", issues)
			}
			if !tt.newBlocked {
				return
			}

			newData := testData()
			_, newIssues, newOK := ValidateNew(&newData, "", "2026-01-01", tt.content)
			if newOK || len(newIssues) == 0 {
				t.Fatalf("ValidateNew misplaced marker = ok=%v issues=%+v, want blocked", newOK, newIssues)
			}
			if !hasValidationIssueContaining(newIssues, "first line") {
				t.Fatalf("ValidateNew misplaced marker issues = %+v, want first-line guidance", newIssues)
			}
		})
	}
}

func TestKeepMarkerlessUncheckedItemValid(t *testing.T) {
	d := editValidationData(keep.BackendPersonal, "TODO", "Draft Q3 report\nduration:: 30m", nil)
	task, issues, ok := ValidateEdited(&d, "task-1", "Draft Q3 report edited\nduration:: 45m\ncustom:: keep me")
	if !ok || len(issues) != 0 {
		t.Fatalf("markerless Keep item blocked: ok=%v issues=%+v", ok, issues)
	}
	if task.Text != "Draft Q3 report edited" || task.Marker != model.MarkerTODO || task.Duration != 45*time.Minute {
		t.Fatalf("Keep task = %+v, want TODO marker, edited title and 45m", task)
	}

	newData := testData()
	newData.Sources = []run.Source{{Name: "", Backend: keep.BackendPersonal, Client: &modelTestClient{}}}
	newTask, newIssues, newOK := ValidateNew(&newData, "", "2026-01-01", "New Keep task\nduration:: 20m")
	if !newOK || len(newIssues) != 0 || newTask.Text != "New Keep task" || newTask.Marker != model.MarkerTODO || newTask.Duration != 20*time.Minute {
		t.Fatalf("markerless new Keep task = (%+v, %+v, %v), want valid TODO", newTask, newIssues, newOK)
	}

	for _, marker := range []string{"DOING", "DONE"} {
		t.Run("unsupported marker "+marker, func(t *testing.T) {
			d := editValidationData(keep.BackendPersonal, "TODO", "Draft Q3 report\nduration:: 30m", nil)
			_, issues, ok := ValidateEdited(&d, "task-1", marker+" Draft Q3 report\nduration:: 30m")
			if ok || len(issues) == 0 {
				t.Fatalf("Keep %s edit = ok=%v issues=%+v, want blocked", marker, ok, issues)
			}
			if !hasValidationIssueContaining(issues, "Keep", "checkbox") {
				t.Fatalf("Keep %s issues = %+v, want native checkbox explanation", marker, issues)
			}
		})
	}
}

func TestDBNativeDurationAndCustomFieldsPreserved(t *testing.T) {
	d := editValidationData(logseq.BackendDB, "DOING", "Review the draft", map[string]any{
		"duration": "30m",
		"custom":   "native keep",
	})
	task, issues, ok := ValidateEdited(&d, "task-1", "Review the draft edited")
	if !ok || len(issues) != 0 {
		t.Fatalf("DB-native duration blocked title edit: ok=%v issues=%+v", ok, issues)
	}
	if task.Text != "Review the draft edited" || task.Marker != model.MarkerDOING || task.Duration != 30*time.Minute {
		t.Fatalf("DB title edit task = %+v, want DOING 30m edited title", task)
	}

	d2 := editValidationData(logseq.BackendDB, "TODO", "Review the draft", map[string]any{"duration": "30m"})
	task2, issues2, ok2 := ValidateEdited(&d2, "task-1", "Review the draft edited\ncustom:: keep me")
	if !ok2 || len(issues2) != 0 || task2.Text != "Review the draft edited" || task2.Duration != 30*time.Minute {
		t.Fatalf("DB custom content field = (%+v, %+v, %v), want valid with native duration", task2, issues2, ok2)
	}

	_, conflictIssues, conflictOK := ValidateEdited(&d2, "task-1", "Review the draft edited\nduration:: 45m")
	if conflictOK || len(conflictIssues) == 0 {
		t.Fatalf("DB native duration change = ok=%v issues=%+v, want blocked", conflictOK, conflictIssues)
	}
	if !hasValidationIssueContaining(conflictIssues, "native", "duration", "30m") {
		t.Fatalf("DB native property conflict issues = %+v, want native duration explanation", conflictIssues)
	}

	_, matchIssues, matchOK := ValidateEdited(&d2, "task-1", "Review the draft edited\nduration:: 30m")
	if !matchOK || len(matchIssues) != 0 {
		t.Fatalf("DB repeated native duration value = ok=%v issues=%+v, want accepted", matchOK, matchIssues)
	}

	_, demoteIssues, demoteOK := ValidateEdited(&d, "task-1", "DONE Review the draft")
	if demoteOK || len(demoteIssues) == 0 {
		t.Fatalf("DB demotion = ok=%v issues=%+v, want blocked", demoteOK, demoteIssues)
	}
}

func TestEditorHintsTeachSyntaxAndOmitKeepUnsupportedFields(t *testing.T) {
	path, _ := editorCmdFor(editorRequest{
		content:  newItemTemplate,
		create:   true,
		target:   "Work / Inbox",
		timeMaps: []string{"deep-work"},
	})
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(path)
	text := string(raw)
	for _, want := range []string{
		"depends:: ((<block-uuid>))",
		"scheduled:: <2026-10-20 Tue 09:00>",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("editor hints missing %q:\n%s", want, text)
		}
	}

	keepPath, _ := editorCmdFor(editorRequest{
		content:  newItemTemplate,
		create:   true,
		target:   "Work / Inbox",
		timeMaps: []string{"deep-work"},
		backend:  keep.BackendPersonal,
	})
	keepRaw, err := os.ReadFile(keepPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(keepPath)
	keepText := string(keepRaw)
	for _, unwanted := range []string{"depends::", "order::", "sequential"} {
		if strings.Contains(keepText, unwanted) {
			t.Fatalf("Keep editor hints contain unsupported %q:\n%s", unwanted, keepText)
		}
	}
	for _, want := range []string{"duration::", "time-map::", "priority::", "deadline::", "scheduled:: <2026-10-20 Tue 09:00>"} {
		if !strings.Contains(keepText, want) {
			t.Fatalf("Keep editor hints missing supported %q:\n%s", want, keepText)
		}
	}
}

func TestNewTaskRequestCarriesKeepBackendForHints(t *testing.T) {
	data := Data{
		Sources:      []run.Source{{Name: "keep", Backend: keep.BackendPersonal, Client: &modelTestClient{}}},
		Inputs:       map[string]resolve.Input{"keep": newItemTestInput("keep", "Work", "Time Maps")},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	var got editorRequest
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		got = req
		return "", nil
	}
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	_ = next
	if got.backend != keep.BackendPersonal {
		t.Fatalf("new task editor backend = %q, want %q", got.backend, keep.BackendPersonal)
	}
}

func TestFirstValidationErrorAppearsAboveLongDraft(t *testing.T) {
	data := editValidationData("", "TODO", "TODO Write the note\nduration:: 30m", nil)
	m := modelForTest(context.Background(), data, nil)
	m.selectedID = "task-1"
	draft := "TODO Write the note\n" + strings.Repeat("filler line\n", 80) + "duration:: banana"
	path := writeTempTask(t, draft)
	next, _ := m.Update(editorFinishedMsg{id: "task-1", path: path})
	invalid := next.(Model)
	if invalid.state != stateInvalid {
		t.Fatalf("state = %v, want invalid", invalid.state)
	}
	view := invalid.View().Content
	errorIndex := strings.Index(view, "bad-property-value")
	draftIndex := strings.Index(view, "filler line")
	if errorIndex < 0 || draftIndex < 0 {
		t.Fatalf("view missing first error (%d) or draft (%d):\n%s", errorIndex, draftIndex, view)
	}
	if errorIndex >= draftIndex {
		t.Fatalf("first validation error is not above the long draft (error %d, draft %d):\n%s", errorIndex, draftIndex, view)
	}
}

func TestAcceptedSQLiteEditReloadsSameTaskAndProperties(t *testing.T) {
	ctx := context.Background()
	client, err := tasksqlite.Open(filepath.Join(t.TempDir(), "tasks.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	page, err := client.CreatePage(ctx, "Inbox")
	if err != nil {
		t.Fatal(err)
	}
	block, err := client.AppendBlock(ctx, page.Name, "TODO Write report\nduration:: 30m")
	if err != nil {
		t.Fatal(err)
	}
	source := run.Source{Name: "local", Backend: tasksqlite.Backend, Client: client}
	res, input, blocks, pageOf, err := run.LoadGraph(ctx, source, "Time Maps", time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	data := Data{
		Sources:      []run.Source{source},
		Inputs:       map[string]resolve.Input{"local": input},
		Tasks:        res.Tasks,
		TimeMaps:     res.TimeMaps,
		Issues:       res.Issues,
		Blocks:       blocks,
		PageOf:       pageOf,
		GraphOf:      map[string]string{block.UUID: "local"},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	edited := "TODO Write report edited\nduration:: 45m\ncustom:: keep me"
	task, issues, ok := ValidateEdited(&data, block.UUID, edited)
	if !ok || len(issues) != 0 || task.Text != "Write report edited" || task.Duration != 45*time.Minute {
		t.Fatalf("ValidateEdited accepted draft = (%+v, %+v, %v)", task, issues, ok)
	}
	msg := saveCmd(ctx, data, block.UUID, edited)().(saveFinishedMsg)
	if msg.err != nil {
		t.Fatalf("saveCmd error = %v", msg.err)
	}
	reloaded, _, reloadedBlocks, _, err := run.LoadGraph(ctx, source, "Time Maps", time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, got := range reloaded.Tasks {
		if got.ID == block.UUID {
			found = true
			if got.Text != "Write report edited" || got.Duration != 45*time.Minute || got.Marker != model.MarkerTODO {
				t.Fatalf("reloaded task = %+v, want edited title, TODO marker and 45m", got)
			}
		}
	}
	if !found {
		t.Fatalf("reloaded tasks = %+v, want %s", reloaded.Tasks, block.UUID)
	}
	if !strings.Contains(reloadedBlocks[block.UUID].Content, "custom:: keep me") {
		t.Fatalf("reloaded block lost custom field: %q", reloadedBlocks[block.UUID].Content)
	}
}
