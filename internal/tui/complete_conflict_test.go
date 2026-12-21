package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
)

func completeContainerData(children []*graph.Block, update func(context.Context, string, string) error) Data {
	container := &graph.Block{
		UUID:     "container-1",
		Content:  "TODO Release project\nduration:: 30m",
		Marker:   "TODO",
		Children: children,
	}
	data := testData()
	data.Tasks = []model.Task{{ID: "container-1", Text: "Release project", Container: true}}
	data.Sources = []run.Source{{Name: "", Client: &modelTestClient{update: update}}}
	data.Blocks = map[string]*graph.Block{"container-1": container}
	data.PageOf = map[string]string{"container-1": "2026-01-01"}
	data.GraphOf = map[string]string{"container-1": ""}
	input := data.Inputs[""]
	input.Trees = map[string][]*graph.Block{"2026-01-01": {container}}
	data.Inputs = map[string]resolve.Input{"": input}
	return data
}

func TestCompleteContainerWarnsAboutPendingDescendants(t *testing.T) {
	updates := 0
	data := completeContainerData([]*graph.Block{
		{UUID: "child-1", Content: "TODO Ship backend\nduration:: 30m"},
		{UUID: "child-2", Content: "DOING QA pass\nduration:: 20m", Marker: "DOING"},
		{UUID: "note-1", Content: "Checklist note", Children: []*graph.Block{
			{UUID: "grandchild-1", Content: "TODO Announce release\nduration:: 15m"},
		}},
		{UUID: "done-1", Content: "DONE Finished earlier", Marker: "DONE", Children: []*graph.Block{
			{UUID: "hidden-1", Content: "TODO Already hidden by DONE"},
		}},
		{UUID: "cancelled-1", Content: "CANCELLED Dropped", Marker: "CANCELLED"},
	}, func(_ context.Context, _, _ string) error {
		updates++
		return nil
	})
	m := modelForTest(context.Background(), data, nil)
	m.ops.fetchBlock = func(_ context.Context, data Data, id string) (string, bool, error) {
		return data.Blocks[id].Content, true, nil
	}

	next, cmd := m.Update(runeKey('c'))
	confirm := next.(Model)
	if confirm.state != stateCompleteConfirm || cmd != nil {
		t.Fatalf("complete start: state=%v cmd=%v, want confirmation", confirm.state, cmd != nil)
	}
	view := confirm.View().Content
	for _, want := range []string{"pending descendants", "Ship backend", "QA pass", "Announce release"} {
		if !strings.Contains(view, want) {
			t.Fatalf("container complete confirmation missing %q:\n%s", want, view)
		}
	}
	for _, unwanted := range []string{"Already hidden by DONE", "Dropped"} {
		if strings.Contains(view, unwanted) {
			t.Fatalf("container complete warning includes already hidden or closed descendant %q:\n%s", unwanted, view)
		}
	}
	if !strings.Contains(view, "3") {
		t.Fatalf("container complete warning missing pending count:\n%s", view)
	}
	next, _ = confirm.Update(runeKey('n'))
	if next.(Model).state != stateList || updates != 0 {
		t.Fatalf("cancel container complete: state=%v updates=%d", next.(Model).state, updates)
	}

	next, _ = m.Update(runeKey('c'))
	_, cmd = next.(Model).Update(runeKey('y'))
	if cmd == nil {
		t.Fatal("confirmed container complete returned no command")
	}
	if _, ok := cmd().(taskActionMsg); !ok || updates != 1 {
		t.Fatalf("confirmed container complete did not write: updates=%d", updates)
	}
}

func TestCompleteContainerWithoutPendingDescendantsDoesNotWarn(t *testing.T) {
	data := completeContainerData([]*graph.Block{
		{UUID: "done-1", Content: "DONE Finished earlier", Marker: "DONE"},
		{UUID: "note-1", Content: "No marker note"},
	}, nil)
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('c'))
	view := next.(Model).View().Content
	if strings.Contains(view, "pending descendants") {
		t.Fatalf("non-container completion warned about pending descendants:\n%s", view)
	}
}

func TestCompletePreservesExternalEditBetweenReviewAndComplete(t *testing.T) {
	loaded := conflictBlock()
	remote := deepCopyBlock(loaded)
	remote.Content = "TODO Draft report\nduration:: 60m\nnote:: written elsewhere"
	remote.PropsText = map[string]any{"duration": "60m"}
	var saved string
	updates := 0
	client := &modelTestClient{
		tree: func(context.Context, string, string) ([]*graph.Block, error) {
			return []*graph.Block{deepCopyBlock(remote)}, nil
		},
		update: func(_ context.Context, _ string, content string) error {
			updates++
			saved = content
			return nil
		},
	}
	data := conflictData(loaded)
	data.Tasks = []model.Task{{ID: "task-1", Text: "Draft report"}}
	data.Sources = []run.Source{{Name: "", Client: client}}
	m := modelForTest(context.Background(), data, nil)

	next, _ := m.Update(runeKey('c'))
	next, cmd := next.(Model).Update(runeKey('y'))
	if cmd == nil {
		t.Fatal("complete returned no command")
	}
	msg, ok := cmd().(actionStaleMsg)
	if !ok {
		t.Fatalf("stale complete result = %T", cmd())
	}
	if msg.completed != "DONE Draft report\nduration:: 60m\nnote:: written elsewhere" {
		t.Fatalf("conflict completion draft = %q, want DONE over latest reviewed content", msg.completed)
	}
	next, _ = next.(Model).Update(msg)
	conflict := next.(Model)
	if conflict.state != stateConflict || updates != 0 {
		t.Fatalf("state=%v updates=%d, want conflict without write", conflict.state, updates)
	}
	view := conflict.View().Content
	for _, want := range []string{"DONE Draft report", "duration:: 60m", "note:: written elsewhere"} {
		if !strings.Contains(view, want) {
			t.Fatalf("conflict view missing %q:\n%s", want, view)
		}
	}
	_, writeCmd := conflict.Update(runeKey('o'))
	if writeCmd == nil {
		t.Fatal("complete anyway returned no command")
	}
	result := writeCmd()
	if res, ok := result.(taskActionMsg); !ok || res.err != nil {
		t.Fatalf("complete anyway result = %#v", result)
	}
	if updates != 1 || saved != "DONE Draft report\nduration:: 60m\nnote:: written elsewhere" {
		t.Fatalf("complete anyway write: updates=%d saved=%q", updates, saved)
	}
}

func TestCompleteRefreshesConflictWhenRemoteChangesAgainBeforeOverride(t *testing.T) {
	loaded := conflictBlock()
	remote := deepCopyBlock(loaded)
	remote.Content = "TODO Draft report\nduration:: 60m\nnote:: first edit"
	remote.PropsText = map[string]any{"duration": "60m"}
	var saved string
	updates := 0
	client := &modelTestClient{
		tree: func(context.Context, string, string) ([]*graph.Block, error) {
			return []*graph.Block{deepCopyBlock(remote)}, nil
		},
		update: func(_ context.Context, _ string, content string) error {
			updates++
			saved = content
			return nil
		},
	}
	data := conflictData(loaded)
	data.Tasks = []model.Task{{ID: "task-1", Text: "Draft report"}}
	data.Sources = []run.Source{{Name: "", Client: client}}
	m := modelForTest(context.Background(), data, nil)

	next, _ := m.Update(runeKey('c'))
	next, cmd := next.(Model).Update(runeKey('y'))
	next, _ = next.(Model).Update(cmd())
	conflict := next.(Model)
	if conflict.state != stateConflict {
		t.Fatalf("state = %v, want conflict", conflict.state)
	}
	remote.Content = "TODO Draft report\nduration:: 90m\nnote:: second edit"
	remote.PropsText = map[string]any{"duration": "90m"}
	next, recheck := conflict.Update(runeKey('o'))
	if recheck == nil {
		t.Fatal("complete anyway returned no recheck command")
	}
	msg, ok := recheck().(actionStaleMsg)
	if !ok {
		t.Fatalf("recheck result = %T, want actionStaleMsg", recheck())
	}
	if msg.completed != "DONE Draft report\nduration:: 90m\nnote:: second edit" {
		t.Fatalf("refreshed completion draft = %q", msg.completed)
	}
	next, _ = next.(Model).Update(msg)
	refreshed := next.(Model)
	if refreshed.state != stateConflict || refreshed.actionContent != msg.completed || updates != 0 {
		t.Fatalf("refreshed conflict: state=%v completed=%q updates=%d", refreshed.state, refreshed.actionContent, updates)
	}
	if view := refreshed.View().Content; !strings.Contains(view, "duration:: 90m") || !strings.Contains(view, "note:: second edit") {
		t.Fatalf("refreshed conflict view missing latest remote:\n%s", view)
	}
	_, writeCmd := refreshed.Update(runeKey('o'))
	if writeCmd == nil {
		t.Fatal("second complete anyway returned no write command")
	}
	if res, ok := writeCmd().(taskActionMsg); !ok || res.err != nil {
		t.Fatalf("second complete anyway result = %#v", writeCmd())
	}
	if updates != 1 || saved != "DONE Draft report\nduration:: 90m\nnote:: second edit" {
		t.Fatalf("second complete anyway write: updates=%d saved=%q", updates, saved)
	}
}

func TestCompleteDoesNotOverwriteRemoteAlreadyDone(t *testing.T) {
	loaded := conflictBlock()
	remote := deepCopyBlock(loaded)
	remote.Content = "DONE Draft report\nduration:: 60m"
	remote.Marker = "DONE"
	remote.PropsText = map[string]any{"duration": "60m"}
	updates := 0
	client := &modelTestClient{
		tree: func(context.Context, string, string) ([]*graph.Block, error) {
			return []*graph.Block{deepCopyBlock(remote)}, nil
		},
		update: func(context.Context, string, string) error {
			updates++
			return nil
		},
	}
	data := conflictData(loaded)
	data.Tasks = []model.Task{{ID: "task-1", Text: "Draft report"}}
	data.Sources = []run.Source{{Name: "", Client: client}}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('c'))
	next, cmd := next.(Model).Update(runeKey('y'))
	next, _ = next.(Model).Update(cmd())
	conflict := next.(Model)
	view := conflict.View().Content
	if strings.Contains(view, "complete anyway") || strings.Contains(view, "o: complete") {
		t.Fatalf("conflict advertises overwrite for already-DONE remote:\n%s", view)
	}
	next, overwriteCmd := conflict.Update(runeKey('o'))
	if overwriteCmd != nil || next.(Model).state != stateConflict || updates != 0 {
		t.Fatalf("overwrite on already-DONE remote: cmd=%v state=%v updates=%d", overwriteCmd != nil, next.(Model).state, updates)
	}
}

func TestCompleteConditionalWriteConflictPreservesConcurrentEdit(t *testing.T) {
	loaded := conflictBlock()
	remote := deepCopyBlock(loaded)
	remote.Content = "TODO Draft report\nduration:: 60m\nnote:: first edit"
	remote.PropsText = map[string]any{"duration": "60m"}
	var saved string
	updates := 0
	conditional := &conditionalWriteClient{
		modelTestClient: &modelTestClient{
			tree: func(context.Context, string, string) ([]*graph.Block, error) {
				return []*graph.Block{deepCopyBlock(remote)}, nil
			},
			update: func(_ context.Context, _ string, content string) error {
				updates++
				saved = content
				return nil
			},
		},
	}
	data := conflictData(loaded)
	data.Tasks = []model.Task{{ID: "task-1", Text: "Draft report"}}
	data.Sources = []run.Source{{Name: "", Client: conditional}}
	m := modelForTest(context.Background(), data, nil)

	next, _ := m.Update(runeKey('c'))
	next, cmd := next.(Model).Update(runeKey('y'))
	next, _ = next.(Model).Update(cmd())
	conflict := next.(Model)
	if conflict.state != stateConflict {
		t.Fatalf("state = %v, want conflict", conflict.state)
	}
	conditional.conflictOnWrite = true
	conditional.onConflict = func() {
		remote.Content = "TODO Draft report\nduration:: 90m\nnote:: concurrent edit"
		remote.PropsText = map[string]any{"duration": "90m"}
	}
	next, writeCmd := conflict.Update(runeKey('o'))
	if writeCmd == nil {
		t.Fatal("complete anyway returned no command")
	}
	msg, ok := writeCmd().(actionStaleMsg)
	if !ok {
		t.Fatalf("conditional conflict result = %T, want actionStaleMsg", writeCmd())
	}
	if msg.completed != "DONE Draft report\nduration:: 90m\nnote:: concurrent edit" {
		t.Fatalf("conditional conflict completion draft = %q", msg.completed)
	}
	if updates != 0 {
		t.Fatalf("updates after conditional conflict = %d, want 0", updates)
	}
	next, _ = next.(Model).Update(msg)
	refreshed := next.(Model)
	if refreshed.state != stateConflict || refreshed.actionContent != msg.completed ||
		!strings.Contains(refreshed.conflictRemote, "concurrent edit") {
		t.Fatalf("refreshed conflict: state=%v completed=%q remote=%q", refreshed.state, refreshed.actionContent, refreshed.conflictRemote)
	}
	conditional.conflictOnWrite = false
	_, retryCmd := refreshed.Update(runeKey('o'))
	if retryCmd == nil {
		t.Fatal("retry complete anyway returned no command")
	}
	if res, ok := retryCmd().(taskActionMsg); !ok || res.err != nil {
		t.Fatalf("retry complete anyway result = %#v", retryCmd())
	}
	if updates != 1 || saved != "DONE Draft report\nduration:: 90m\nnote:: concurrent edit" {
		t.Fatalf("retry complete write: updates=%d saved=%q", updates, saved)
	}
}

func TestCompleteConflictShowsContainerWarning(t *testing.T) {
	loaded := completeContainerData([]*graph.Block{
		{UUID: "child-1", Content: "TODO Ship backend\nduration:: 30m"},
	}, nil).Blocks["container-1"]
	remote := deepCopyBlock(loaded)
	remote.Content = "TODO Release project\nduration:: 60m"
	var updates int
	client := &modelTestClient{
		tree: func(context.Context, string, string) ([]*graph.Block, error) {
			return []*graph.Block{deepCopyBlock(remote)}, nil
		},
		update: func(context.Context, string, string) error {
			updates++
			return nil
		},
	}
	data := completeContainerData(loaded.Children, nil)
	data.Sources = []run.Source{{Name: "", Client: client}}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('c'))
	confirm := next.(Model)
	if !strings.Contains(confirm.View().Content, "pending descendants") {
		t.Fatalf("container confirmation missing warning:\n%s", confirm.View().Content)
	}
	next, cmd := confirm.Update(runeKey('y'))
	if cmd == nil {
		t.Fatal("container complete returned no command")
	}
	next, _ = next.(Model).Update(cmd())
	conflict := next.(Model)
	if conflict.state != stateConflict {
		t.Fatalf("state = %v, want conflict", conflict.state)
	}
	if view := conflict.View().Content; !strings.Contains(view, "pending descendants") || !strings.Contains(view, "Ship backend") {
		t.Fatalf("container conflict view missing warning:\n%s", view)
	}
	next, _ = conflict.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if next.(Model).state != stateList || updates != 0 {
		t.Fatalf("abort conflict: state=%v updates=%d", next.(Model).state, updates)
	}
}
