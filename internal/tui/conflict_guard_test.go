package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
)

func conflictBlock() *graph.Block {
	return &graph.Block{
		UUID:      "task-1",
		Content:   "TODO Draft report\nduration:: 30m",
		Marker:    "TODO",
		PropsText: map[string]any{"duration": "30m"},
	}
}

func conflictData(block *graph.Block) Data {
	data := testData()
	data.Blocks["task-1"] = deepCopyBlock(block)
	input := data.Inputs[""]
	input.Pages = []*graph.Page{{Name: "2026-01-01", UUID: "page-1"}, {Name: "Time Maps", UUID: "tm"}}
	input.Trees = deepCopyTrees(input.Trees)
	input.Trees["2026-01-01"] = []*graph.Block{deepCopyBlock(block)}
	data.Inputs = map[string]resolve.Input{"": input}
	data.PageOf["task-1"] = "2026-01-01"
	data.GraphOf["task-1"] = ""
	return data
}

func startConflictEdit(t *testing.T, data Data, client *modelTestClient, draft string, updateCalls *int) (Model, tea.Cmd) {
	t.Helper()
	data.Sources = []run.Source{{Name: "", Client: client}}
	m := modelForTest(context.Background(), data, nil)
	path := writeTempTask(t, draft)
	next, cmd := m.Update(editorFinishedMsg{id: "task-1", path: path})
	return next.(Model), cmd
}

func expectStaleConflict(t *testing.T, m Model, cmd tea.Cmd, updates *int) Model {
	t.Helper()
	if cmd == nil {
		t.Fatalf("valid edit returned no guarded save command; state=%v status=%q", m.state, m.status)
	}
	msg := cmd()
	if _, ok := msg.(staleWriteMsg); !ok {
		t.Fatalf("save result = %T (%+v), want staleWriteMsg", msg, msg)
	}
	next, _ := m.Update(msg)
	conflict := next.(Model)
	if conflict.state != stateConflict {
		t.Fatalf("state after stale write = %v, want conflict", conflict.state)
	}
	if *updates != 0 {
		t.Fatalf("update calls = %d, want 0", *updates)
	}
	if conflict.editedContent != "TODO Draft report\nduration:: 45m" {
		t.Fatalf("draft = %q, want preserved", conflict.editedContent)
	}
	return conflict
}

func TestCheckboxOnlyChangeBlocksEdit(t *testing.T) {
	loaded := conflictBlock()
	remote := deepCopyBlock(loaded)
	remote.Marker = "DONE"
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
	m, cmd := startConflictEdit(t, conflictData(loaded), client, "TODO Draft report\nduration:: 45m", &updates)
	conflict := expectStaleConflict(t, m, cmd, &updates)
	if view := conflict.View().Content; !strings.Contains(view, "marker: TODO -> DONE") {
		t.Fatalf("checkbox-only conflict view missing marker change:\n%s", view)
	}
}

func TestNativePropertyChangeBlocksEdit(t *testing.T) {
	loaded := conflictBlock()
	loaded.Properties = map[string]any{"duration": "30m"}
	loaded.PropsText = nil
	remote := deepCopyBlock(loaded)
	remote.Properties = map[string]any{"duration": "60m"}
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
	m, cmd := startConflictEdit(t, conflictData(loaded), client, "TODO Draft report\nduration:: 45m", &updates)
	conflict := expectStaleConflict(t, m, cmd, &updates)
	if view := conflict.View().Content; !strings.Contains(view, "duration 30m -> 60m") {
		t.Fatalf("native property conflict view missing property change:\n%s", view)
	}
}

type pageMoveTestClient struct {
	*modelTestClient
	pages []*graph.Page
}

func (c *pageMoveTestClient) Pages(context.Context) ([]*graph.Page, error) {
	return c.pages, nil
}

func TestTargetIdentityChangeBlocksEdit(t *testing.T) {
	t.Run("moved within the page", func(t *testing.T) {
		loaded := conflictBlock()
		remote := deepCopyBlock(loaded)
		updates := 0
		parent := &graph.Block{UUID: "container-1", Content: "Container", Children: []*graph.Block{remote}}
		client := &modelTestClient{
			tree: func(context.Context, string, string) ([]*graph.Block, error) {
				return []*graph.Block{parent}, nil
			},
			update: func(context.Context, string, string) error {
				updates++
				return nil
			},
		}
		m, cmd := startConflictEdit(t, conflictData(loaded), client, "TODO Draft report\nduration:: 45m", &updates)
		expectStaleConflict(t, m, cmd, &updates)
	})

	t.Run("moved to another page", func(t *testing.T) {
		loaded := conflictBlock()
		remote := deepCopyBlock(loaded)
		updates := 0
		client := &pageMoveTestClient{
			modelTestClient: &modelTestClient{
				tree: func(_ context.Context, _ string, name string) ([]*graph.Block, error) {
					if name == "Moved" {
						return []*graph.Block{deepCopyBlock(remote)}, nil
					}
					return nil, nil
				},
				update: func(context.Context, string, string) error {
					updates++
					return nil
				},
			},
			pages: []*graph.Page{{Name: "Moved", UUID: "page-2"}},
		}
		data := conflictData(loaded)
		data.Sources = []run.Source{{Name: "", Client: client}}
		m := modelForTest(context.Background(), data, nil)
		path := writeTempTask(t, "TODO Draft report\nduration:: 45m")
		next, cmd := m.Update(editorFinishedMsg{id: "task-1", path: path})
		conflict := expectStaleConflict(t, next.(Model), cmd, &updates)
		if conflict.conflictMissing {
			t.Fatal("moved target reported as missing")
		}
		if view := conflict.View().Content; !strings.Contains(view, "target identity:") {
			t.Fatalf("moved target conflict view missing identity detail:\n%s", view)
		}
	})

	t.Run("moved before override keeps draft", func(t *testing.T) {
		loaded := conflictBlock()
		remote := deepCopyBlock(loaded)
		remote.Content = "TODO Draft report\nduration:: 60m"
		remote.PropsText = map[string]any{"duration": "60m"}
		updates := 0
		moved := false
		client := &modelTestClient{
			tree: func(context.Context, string, string) ([]*graph.Block, error) {
				if moved {
					parent := &graph.Block{UUID: "container-1", Content: "Container", Children: []*graph.Block{deepCopyBlock(remote)}}
					return []*graph.Block{parent}, nil
				}
				return []*graph.Block{deepCopyBlock(remote)}, nil
			},
			update: func(context.Context, string, string) error {
				updates++
				return nil
			},
		}
		m, cmd := startConflictEdit(t, conflictData(loaded), client, "TODO Draft report\nduration:: 45m", &updates)
		conflict := expectStaleConflict(t, m, cmd, &updates)
		moved = true
		next, recheck := conflict.Update(runeKey('o'))
		if recheck == nil {
			t.Fatal("override returned no recheck command")
		}
		msg := recheck()
		next, _ = next.(Model).Update(msg)
		refreshed := next.(Model)
		if refreshed.state != stateConflict || refreshed.editedContent != "TODO Draft report\nduration:: 45m" || updates != 0 {
			t.Fatalf("moved override: state=%v draft=%q updates=%d", refreshed.state, refreshed.editedContent, updates)
		}
	})
}

func TestVanishedTargetDisablesOverwriteInKeysFooterAndHelp(t *testing.T) {
	loaded := conflictBlock()
	updates := 0
	client := &modelTestClient{
		tree: func(context.Context, string, string) ([]*graph.Block, error) {
			return nil, nil
		},
		update: func(context.Context, string, string) error {
			updates++
			return nil
		},
	}
	draft := "TODO Draft report\nduration:: 45m"
	m, cmd := startConflictEdit(t, conflictData(loaded), client, draft, &updates)
	conflict := expectStaleConflict(t, m, cmd, &updates)
	if !conflict.conflictMissing {
		t.Fatal("vanished target not marked missing")
	}
	view := conflict.View().Content
	if strings.Contains(view, "o: overwrite") || strings.Contains(view, "overwrite with draft") {
		t.Fatalf("missing conflict footer advertises overwrite:\n%s", view)
	}
	next, helpKey := conflict.Update(runeKey('?'))
	if helpKey != nil {
		t.Fatalf("opening help returned a command: %v", helpKey != nil)
	}
	help := next.(Model).View().Content
	if strings.Contains(help, "overwrite with draft") || strings.Contains(help, "o:") {
		t.Fatalf("missing conflict help advertises overwrite:\n%s", help)
	}
	next, overwriteCmd := conflict.Update(runeKey('o'))
	after := next.(Model)
	if overwriteCmd != nil || after.state != stateConflict || after.editedContent != draft || updates != 0 {
		t.Fatalf("overwrite on vanished target: cmd=%v state=%v draft=%q updates=%d", overwriteCmd != nil, after.state, after.editedContent, updates)
	}
}

func TestOverrideRechecksAndKeepsDraftWhenChangedAgain(t *testing.T) {
	loaded := conflictBlock()
	remote := deepCopyBlock(loaded)
	remote.Content = "TODO Draft report\nduration:: 60m"
	remote.PropsText = map[string]any{"duration": "60m"}
	updates := 0
	var saved string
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
	draft := "TODO Draft report\nduration:: 45m"
	m, cmd := startConflictEdit(t, conflictData(loaded), client, draft, &updates)
	conflict := expectStaleConflict(t, m, cmd, &updates)
	remote.Content = "TODO Draft report\nduration:: 90m"
	remote.PropsText = map[string]any{"duration": "90m"}
	next, recheck := conflict.Update(runeKey('o'))
	if recheck == nil {
		t.Fatal("override returned no recheck command")
	}
	msg := recheck()
	sw, ok := msg.(staleWriteMsg)
	if !ok {
		t.Fatalf("override recheck result = %T, want staleWriteMsg", msg)
	}
	if !sw.found || !strings.Contains(sw.remote, "duration:: 90m") {
		t.Fatalf("override recheck message = %+v, want fresh 90m remote", sw)
	}
	next, _ = next.(Model).Update(sw)
	refreshed := next.(Model)
	if refreshed.state != stateConflict || refreshed.editedContent != draft || !strings.Contains(refreshed.conflictRemote, "duration:: 90m") || updates != 0 {
		t.Fatalf("after changed override: state=%v draft=%q remote=%q updates=%d", refreshed.state, refreshed.editedContent, refreshed.conflictRemote, updates)
	}
	_, writeCmd := refreshed.Update(runeKey('o'))
	if writeCmd == nil {
		t.Fatal("second override returned no write command")
	}
	res := writeCmd()
	if sf, ok := res.(saveFinishedMsg); !ok || sf.err != nil {
		t.Fatalf("second override result = %#v, want save success", res)
	}
	if updates != 1 || saved != draft {
		t.Fatalf("second override write: updates=%d saved=%q", updates, saved)
	}
}

func TestOverrideVanishedBeforeOverwriteKeepsDraft(t *testing.T) {
	loaded := conflictBlock()
	remote := deepCopyBlock(loaded)
	remote.Content = "TODO Draft report\nduration:: 60m"
	remote.PropsText = map[string]any{"duration": "60m"}
	updates := 0
	present := true
	client := &modelTestClient{
		tree: func(context.Context, string, string) ([]*graph.Block, error) {
			if !present {
				return nil, nil
			}
			return []*graph.Block{deepCopyBlock(remote)}, nil
		},
		update: func(context.Context, string, string) error {
			updates++
			return nil
		},
	}
	draft := "TODO Draft report\nduration:: 45m"
	m, cmd := startConflictEdit(t, conflictData(loaded), client, draft, &updates)
	conflict := expectStaleConflict(t, m, cmd, &updates)
	present = false
	next, recheck := conflict.Update(runeKey('o'))
	if recheck == nil {
		t.Fatal("override returned no recheck command")
	}
	msg := recheck()
	if _, ok := msg.(staleWriteMsg); !ok {
		t.Fatalf("vanished override result = %T, want staleWriteMsg", msg)
	}
	next, _ = next.(Model).Update(msg)
	refreshed := next.(Model)
	if refreshed.state != stateConflict || !refreshed.conflictMissing || refreshed.editedContent != draft || updates != 0 {
		t.Fatalf("vanished override: state=%v missing=%v draft=%q updates=%d", refreshed.state, refreshed.conflictMissing, refreshed.editedContent, updates)
	}
	if view := refreshed.View().Content; strings.Contains(view, "overwrite") {
		t.Fatalf("vanished override still advertises overwrite:\n%s", view)
	}
}

func TestActionOverrideRechecksBeforeWriting(t *testing.T) {
	loaded := conflictBlock()
	remote := deepCopyBlock(loaded)
	remote.Content = "TODO Draft report\nduration:: 60m"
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
	if cmd == nil {
		t.Fatal("complete returned no command")
	}
	msg := cmd()
	if _, ok := msg.(actionStaleMsg); !ok {
		t.Fatalf("stale complete result = %T", msg)
	}
	next, _ = next.(Model).Update(msg)
	conflict := next.(Model)
	remote.Content = "TODO Draft report\nduration:: 90m"
	remote.PropsText = map[string]any{"duration": "90m"}
	next, recheck := conflict.Update(runeKey('o'))
	if recheck == nil {
		t.Fatal("action override returned no recheck command")
	}
	msg = recheck()
	as, ok := msg.(actionStaleMsg)
	if !ok {
		t.Fatalf("action override recheck = %T, want actionStaleMsg", msg)
	}
	if !strings.Contains(as.remote, "duration:: 90m") || !strings.Contains(as.completed, "DONE Draft report") {
		t.Fatalf("action override stale message = %+v", as)
	}
	next, _ = next.(Model).Update(as)
	refreshed := next.(Model)
	if refreshed.state != stateConflict || refreshed.conflictAction != actionComplete || refreshed.actionContent != as.completed || updates != 0 {
		t.Fatalf("after action changed override: state=%v action=%v completed=%q updates=%d", refreshed.state, refreshed.conflictAction, refreshed.actionContent, updates)
	}
}

func TestConditionalWriteConflictRefreshesConflict(t *testing.T) {
	loaded := conflictBlock()
	remote := deepCopyBlock(loaded)
	remote.Content = "TODO Draft report\nduration:: 60m"
	remote.PropsText = map[string]any{"duration": "60m"}
	updates := 0
	conditional := &conditionalWriteClient{
		modelTestClient: &modelTestClient{
			tree: func(context.Context, string, string) ([]*graph.Block, error) {
				return []*graph.Block{deepCopyBlock(remote)}, nil
			},
			update: func(context.Context, string, string) error {
				updates++
				return nil
			},
		},
	}
	data := conflictData(loaded)
	data.Sources = []run.Source{{Name: "", Client: conditional}}
	m := modelForTest(context.Background(), data, nil)
	path := writeTempTask(t, "TODO Draft report\nduration:: 45m")
	next, cmd := m.Update(editorFinishedMsg{id: "task-1", path: path})
	conflict := expectStaleConflict(t, next.(Model), cmd, &updates)
	conditional.conflictOnWrite = true
	remote.Content = "TODO Draft report\nduration:: 90m"
	remote.PropsText = map[string]any{"duration": "90m"}
	next, recheck := conflict.Update(runeKey('o'))
	if recheck == nil {
		t.Fatal("override returned no recheck command")
	}
	// The recheck sees 90m, which differs from the 60m shown in the conflict.
	msg := recheck()
	if sw, ok := msg.(staleWriteMsg); !ok || !strings.Contains(sw.remote, "duration:: 90m") {
		t.Fatalf("recheck result = %#v, want refreshed staleWriteMsg", msg)
	}
	next, _ = next.(Model).Update(msg)
	refreshed := next.(Model)
	if refreshed.state != stateConflict || updates != 0 || refreshed.editedContent != "TODO Draft report\nduration:: 45m" {
		t.Fatalf("conditional stale: state=%v updates=%d draft=%q", refreshed.state, updates, refreshed.editedContent)
	}
}

type conditionalWriteClient struct {
	*modelTestClient
	conflictOnWrite bool
	onConflict      func()
}

func (c *conditionalWriteClient) UpdateBlockIfUnchanged(ctx context.Context, id, content, expected string) error {
	if c.conflictOnWrite {
		if c.onConflict != nil {
			c.onConflict()
		}
		return graph.ErrWriteConflict
	}
	return c.UpdateBlock(ctx, id, content)
}

func (c *conditionalWriteClient) DeleteBlockIfUnchanged(ctx context.Context, id, expected string) error {
	if c.conflictOnWrite {
		if c.onConflict != nil {
			c.onConflict()
		}
		return graph.ErrWriteConflict
	}
	return c.DeleteBlock(ctx, id)
}

var _ = errors.Is

func TestAtomicConflictAfterRecheckKeepsDraft(t *testing.T) {
	loaded := conflictBlock()
	remote := deepCopyBlock(loaded)
	remote.Content = "TODO Draft report\nduration:: 60m"
	remote.PropsText = map[string]any{"duration": "60m"}
	updates := 0
	conditional := &conditionalWriteClient{
		modelTestClient: &modelTestClient{
			tree: func(context.Context, string, string) ([]*graph.Block, error) {
				return []*graph.Block{deepCopyBlock(remote)}, nil
			},
			update: func(context.Context, string, string) error {
				updates++
				return nil
			},
		},
	}
	data := conflictData(loaded)
	data.Sources = []run.Source{{Name: "", Client: conditional}}
	m := modelForTest(context.Background(), data, nil)
	path := writeTempTask(t, "TODO Draft report\nduration:: 45m")
	next, cmd := m.Update(editorFinishedMsg{id: "task-1", path: path})
	conflict := expectStaleConflict(t, next.(Model), cmd, &updates)
	conditional.conflictOnWrite = true
	conditional.onConflict = func() {
		remote.Content = "TODO Draft report\nduration:: 90m"
		remote.PropsText = map[string]any{"duration": "90m"}
	}
	next, recheck := conflict.Update(runeKey('o'))
	if recheck == nil {
		t.Fatal("override returned no recheck command")
	}
	msg := recheck()
	if sw, ok := msg.(staleWriteMsg); !ok {
		t.Fatalf("conditional write conflict result = %T, want staleWriteMsg", msg)
	} else if !sw.found || !strings.Contains(sw.remote, "duration:: 90m") {
		t.Fatalf("conditional write conflict message = %+v, want refreshed 90m", sw)
	}
	next, _ = next.(Model).Update(msg)
	refreshed := next.(Model)
	if refreshed.state != stateConflict || refreshed.editedContent != "TODO Draft report\nduration:: 45m" || updates != 0 || !strings.Contains(refreshed.conflictRemote, "duration:: 90m") {
		t.Fatalf("conditional conflict: state=%v draft=%q updates=%d remote=%q", refreshed.state, refreshed.editedContent, updates, refreshed.conflictRemote)
	}
}
