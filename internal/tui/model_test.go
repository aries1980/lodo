package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/run"
	"github.com/aries1980/lodo/internal/theme"
)

type modelTestClient struct {
	update      func(context.Context, string, string) error
	delete      func(context.Context, string) error
	appendBlock func(context.Context, string, string) (*graph.Block, error)
	createPage  func(context.Context, string) (*graph.Page, error)
	page        func(context.Context, string, string) (*graph.Page, error)
	tree        func(context.Context, string, string) ([]*graph.Block, error)
}

func (c *modelTestClient) Ping(context.Context) error { return nil }

func (c *modelTestClient) Pages(context.Context) ([]*graph.Page, error) { return nil, nil }

func (c *modelTestClient) Page(ctx context.Context, uuid, name string) (*graph.Page, error) {
	if c.page != nil {
		return c.page(ctx, uuid, name)
	}
	return nil, nil
}

func (c *modelTestClient) Tree(ctx context.Context, uuid, name string) ([]*graph.Block, error) {
	if c.tree != nil {
		return c.tree(ctx, uuid, name)
	}
	return nil, nil
}

func (c *modelTestClient) CreatePage(ctx context.Context, name string) (*graph.Page, error) {
	if c.createPage != nil {
		return c.createPage(ctx, name)
	}
	return nil, nil
}

func (c *modelTestClient) AppendBlock(ctx context.Context, page, content string) (*graph.Block, error) {
	if c.appendBlock != nil {
		return c.appendBlock(ctx, page, content)
	}
	return nil, nil
}

func (c *modelTestClient) UpdateBlock(ctx context.Context, id, content string) error {
	if c.update != nil {
		return c.update(ctx, id, content)
	}
	return nil
}

func (c *modelTestClient) DeleteBlock(ctx context.Context, id string) error {
	if c.delete != nil {
		return c.delete(ctx, id)
	}
	return nil
}

func (c *modelTestClient) InsertBlock(context.Context, string, string) (*graph.Block, error) {
	return nil, nil
}

func (c *modelTestClient) SetBlockProperty(context.Context, string, string, any) error {
	return nil
}

func modelForTest(ctx context.Context, data Data, reload func(context.Context) (Data, error)) Model {
	return NewModel(ctx, data, reload, theme.For(theme.Concrete))
}

func TestEditorFailureIsVisibleAndTempFileIsRemoved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "editor.md")
	if err := os.WriteFile(path, []byte("unsaved"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := modelForTest(context.Background(), testData(), nil)
	m.pendingTmp = path

	next, _ := m.Update(editorFinishedMsg{id: "task-1", path: path, err: errors.New("editor exited 1")})
	got := next.(Model)
	if !strings.Contains(got.View().Content, "editor exited 1") {
		t.Fatalf("editor failure not visible:\n%s", got.View().Content)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temp file stat error = %v, want removed", err)
	}
}

func TestEditorReadFailureIsVisible(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.md")
	m := modelForTest(context.Background(), testData(), nil)
	m.pendingTmp = path

	next, _ := m.Update(editorFinishedMsg{id: "task-1", path: path})
	got := next.(Model)
	if !strings.Contains(got.View().Content, "cannot read temp file") {
		t.Fatalf("editor read failure not visible:\n%s", got.View().Content)
	}
}

func TestPartialWriteFailureIsVisible(t *testing.T) {
	m := modelForTest(context.Background(), testData(), nil)
	next, _ := m.Update(saveFinishedMsg{
		id:      "task-1",
		content: "TODO Write the note updated\nduration:: 45m",
		err:     errors.New("block content was updated, but DB Status sync failed"),
	})
	got := next.(Model)
	if !strings.Contains(got.View().Content, "DB Status sync failed") {
		t.Fatalf("partial write failure not visible:\n%s", got.View().Content)
	}
}

func TestEditorSaveStripsIndentedHint(t *testing.T) {
	var gotContent string
	client := &modelTestClient{update: func(ctx context.Context, id, content string) error {
		if id != "task-1" {
			t.Fatalf("updated id = %q, want task-1", id)
		}
		gotContent = content
		return nil
	}}
	data := testData()
	data.Sources = []run.Source{{Client: client}}
	m := modelForTest(context.Background(), data, nil)
	m.ops.fetchBlock = func(_ context.Context, data Data, id string) (string, bool, error) {
		return data.Blocks[id].Content, true, nil
	}
	path := filepath.Join(t.TempDir(), "editor.md")
	content := "TODO Write the note updated\nduration:: 45m\n  # lodo-tui: hidden hint"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	next, cmd := m.Update(editorFinishedMsg{id: "task-1", path: path})
	if cmd == nil {
		t.Fatal("valid edit returned no save command")
	}
	commandResult := cmd()
	msg, ok := commandResult.(saveFinishedMsg)
	if !ok {
		t.Fatalf("save command returned %T, want saveFinishedMsg", commandResult)
	}
	if msg.err != nil {
		t.Fatalf("save error = %v, want success", msg.err)
	}
	if strings.Contains(gotContent, "lodo-tui:") {
		t.Fatalf("editor hint survived save:\n%s", gotContent)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temp file stat error = %v, want removed after read", err)
	}
	if got := next.(Model).state; got != stateSaving {
		t.Fatalf("state after valid edit = %v, want saving", got)
	}
}

func TestQuitCancelsSessionContextUsedBySave(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	client := &modelTestClient{update: func(ctx context.Context, _, _ string) error {
		return ctx.Err()
	}}
	data := testData()
	data.Sources = []run.Source{{Client: client}}
	m := modelForTest(ctx, data, nil)
	m.cancel = cancel
	m.ops.fetchBlock = func(_ context.Context, data Data, id string) (string, bool, error) {
		return data.Blocks[id].Content, true, nil
	}
	path := filepath.Join(t.TempDir(), "editor.md")
	if err := os.WriteFile(path, []byte("TODO Write the note updated\nduration:: 45m"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, cmd := m.Update(editorFinishedMsg{id: "task-1", path: path})
	if cmd == nil {
		t.Fatal("valid edit returned no save command")
	}
	if _, quit := m.quit(); quit == nil {
		t.Fatal("quit returned no command")
	}
	result := cmd().(saveFinishedMsg)
	if !errors.Is(result.err, context.Canceled) {
		t.Fatalf("save error = %v, want context cancellation", result.err)
	}
}

func TestReloadFailurePreventsEditingStaleDataAndCanRetry(t *testing.T) {
	reloads := 0
	m := modelForTest(context.Background(), testData(), func(context.Context) (Data, error) {
		reloads++
		if reloads == 1 {
			return Data{}, errors.New("Logseq unavailable")
		}
		return testData(), nil
	})
	m.state = stateSaving
	m.selectedID = "task-1"

	next, firstReloadCmd := m.Update(saveFinishedMsg{id: "task-1"})
	if firstReloadCmd == nil {
		t.Fatal("successful save returned no reload command")
	}
	firstReload, ok := firstReloadCmd().(reloadedMsg)
	if !ok || firstReload.err == nil {
		t.Fatalf("first reload result = %#v, want failure", firstReload)
	}
	next, _ = next.Update(firstReload)
	got := next.(Model)
	if got.state != stateReloadFailed {
		t.Fatalf("state = %v, want reload-failed", got.state)
	}
	if !strings.Contains(got.View().Content, "Save completed, but reload failed") ||
		!strings.Contains(got.View().Content, "Logseq unavailable") {
		t.Fatalf("reload failure not visible:\n%s", got.View().Content)
	}
	next, _ = got.Update(runeKey('e'))
	if next.(Model).state != stateReloadFailed {
		t.Fatalf("editing key left reload-failed state: %v", next.(Model).state)
	}
	retryModel, retryCmd := got.Update(runeKey('r'))
	if retryCmd == nil {
		t.Fatal("retry key returned no reload command")
	}
	reloaded, ok := retryCmd().(reloadedMsg)
	if !ok || reloaded.err != nil {
		t.Fatalf("reload command result = %#v, want success", reloaded)
	}
	after, _ := retryModel.Update(reloaded)
	if after.(Model).state != stateList {
		t.Fatalf("state after successful retry = %v, want list", after.(Model).state)
	}
}
