package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
	"github.com/aries1980/lodo/internal/sqlite"
)

func TestFetchBlockContentUsesSourcePageAndFindsNestedBlock(t *testing.T) {
	var gotUUID, gotPage string
	client := &modelTestClient{tree: func(_ context.Context, uuid, name string) ([]*graph.Block, error) {
		gotUUID, gotPage = uuid, name
		return []*graph.Block{
			{UUID: "other", Content: "TODO Other\nduration:: 30m"},
			{
				UUID:    "parent",
				Content: "Parent note",
				Children: []*graph.Block{
					{UUID: "task-1", Content: "TODO Nested task\nduration:: 45m"},
				},
			},
		}, nil
	}}
	data := testData()
	data.GraphOf["task-1"] = "work"
	data.PageOf["task-1"] = "Journal"
	input := data.Inputs[""]
	input.Pages = []*graph.Page{nil, {Name: "Other", UUID: "other-uuid"}, {Name: "Journal", UUID: "journal-uuid"}}
	data.Inputs = map[string]resolve.Input{"work": input}
	data.Sources = []run.Source{{Name: "work", Client: client}}

	content, found, err := fetchBlockContent(context.Background(), data, "task-1")
	if err != nil || !found || content != "TODO Nested task\nduration:: 45m" {
		t.Fatalf("fetchBlockContent = (%q, %v, %v), want nested block content", content, found, err)
	}
	if gotUUID != "journal-uuid" || gotPage != "Journal" {
		t.Fatalf("Tree called with uuid=%q page=%q, want journal-uuid/Journal", gotUUID, gotPage)
	}
}

func TestFetchBlockContentNotFoundAndErrors(t *testing.T) {
	t.Run("block missing", func(t *testing.T) {
		client := &modelTestClient{tree: func(context.Context, string, string) ([]*graph.Block, error) {
			return []*graph.Block{{UUID: "other", Content: "TODO Other"}}, nil
		}}
		data := testData()
		data.GraphOf["task-1"] = "work"
		data.PageOf["task-1"] = "Journal"
		data.Sources = []run.Source{{Name: "work", Client: client}}
		content, found, err := fetchBlockContent(context.Background(), data, "task-1")
		if err != nil || found || content != "" {
			t.Fatalf("fetchBlockContent missing = (%q, %v, %v), want empty/not-found/nil", content, found, err)
		}
	})

	t.Run("tree error", func(t *testing.T) {
		boom := errors.New("tree failed")
		client := &modelTestClient{tree: func(context.Context, string, string) ([]*graph.Block, error) {
			return nil, boom
		}}
		data := testData()
		data.GraphOf["task-1"] = "work"
		data.Sources = []run.Source{{Name: "work", Client: client}}
		_, found, err := fetchBlockContent(context.Background(), data, "task-1")
		if found || !errors.Is(err, boom) {
			t.Fatalf("fetchBlockContent error = (%v, %v), want boom", found, err)
		}
	})

	t.Run("missing source", func(t *testing.T) {
		data := testData()
		data.GraphOf["task-1"] = "work"
		data.Sources = []run.Source{{Name: "family", Client: &modelTestClient{}}}
		_, found, err := fetchBlockContent(context.Background(), data, "task-1")
		if found || err == nil || !strings.Contains(err.Error(), `no task source for graph "work"`) {
			t.Fatalf("fetchBlockContent missing source = (%v, %v), want source error", found, err)
		}
	})

	t.Run("nil client and nil maps", func(t *testing.T) {
		data := Data{Sources: []run.Source{{Name: "work", Client: nil}}}
		data.GraphOf = map[string]string{"task-1": "work"}
		_, found, err := fetchBlockContent(context.Background(), data, "task-1")
		if found || err == nil || !strings.Contains(err.Error(), `no task source for graph "work"`) {
			t.Fatalf("fetchBlockContent nil client = (%v, %v), want source error", found, err)
		}
		_, found, err = fetchBlockContent(context.Background(), Data{}, "task-1")
		if found || err == nil {
			t.Fatalf("fetchBlockContent nil data = (%v, %v), want source error", found, err)
		}
	})
}

func TestSaveCmdUpdatesStrippedContent(t *testing.T) {
	var updatedID, updatedContent string
	client := &modelTestClient{update: func(_ context.Context, id, content string) error {
		updatedID, updatedContent = id, content
		return nil
	}}
	data := testData()
	data.GraphOf["task-1"] = "work"
	data.Sources = []run.Source{{Name: "work", Client: client}}
	raw := "TODO Write the note\nduration:: 45m\n  # lodo-tui: hidden hint"

	msg, ok := saveCmd(context.Background(), data, "task-1", raw)().(saveFinishedMsg)
	if !ok {
		t.Fatal("saveCmd did not return saveFinishedMsg")
	}
	if msg.err != nil || msg.id != "task-1" || msg.content != raw {
		t.Fatalf("save result = %+v, want success with original draft", msg)
	}
	if updatedID != "task-1" || updatedContent != "TODO Write the note\nduration:: 45m" {
		t.Fatalf("UpdateBlock = (%q, %q), want stripped content", updatedID, updatedContent)
	}
}

func TestSaveCmdPropagatesUpdateErrorAndMissingSource(t *testing.T) {
	t.Run("update error", func(t *testing.T) {
		boom := errors.New("backend offline")
		client := &modelTestClient{update: func(context.Context, string, string) error {
			return boom
		}}
		data := testData()
		data.Sources = []run.Source{{Name: "", Client: client}}
		msg := saveCmd(context.Background(), data, "task-1", "TODO Updated\nduration:: 45m")().(saveFinishedMsg)
		if !errors.Is(msg.err, boom) || msg.id != "task-1" {
			t.Fatalf("save error result = %+v, want backend error", msg)
		}
	})

	t.Run("missing source", func(t *testing.T) {
		data := testData()
		data.GraphOf["task-1"] = "work"
		data.Sources = []run.Source{{Name: "other", Client: &modelTestClient{}}}
		msg := saveCmd(context.Background(), data, "task-1", "TODO Updated\nduration:: 45m")().(saveFinishedMsg)
		if msg.err == nil || !strings.Contains(msg.err.Error(), `no task source for graph "work"`) {
			t.Fatalf("save error result = %+v, want missing source error", msg)
		}
	})
}

func TestNewItemSaveCmdProductionPaths(t *testing.T) {
	content := "TODO New task\nduration:: 20m"

	t.Run("existing page", func(t *testing.T) {
		var page, appended string
		client := &modelTestClient{appendBlock: func(_ context.Context, p, c string) (*graph.Block, error) {
			page, appended = p, c
			return &graph.Block{UUID: "new-1"}, nil
		}}
		data := Data{Sources: []run.Source{{Name: "local", Backend: sqlite.Backend, Client: client}}}
		msg := newItemSaveCmd(context.Background(), data, "local", "Inbox", false, content)().(saveFinishedMsg)
		if msg.err != nil || msg.id != "new-1" || msg.pageCreated || page != "Inbox" || appended != content {
			t.Fatalf("existing page save = %+v page=%q content=%q", msg, page, appended)
		}
	})

	t.Run("new page", func(t *testing.T) {
		var created, appendedPage string
		client := &modelTestClient{
			createPage: func(_ context.Context, name string) (*graph.Page, error) {
				created = name
				return &graph.Page{Name: name}, nil
			},
			appendBlock: func(_ context.Context, p, _ string) (*graph.Block, error) {
				appendedPage = p
				return &graph.Block{UUID: "new-page-task"}, nil
			},
		}
		data := Data{Sources: []run.Source{{Name: "local", Backend: sqlite.Backend, Client: client}}}
		msg := newItemSaveCmd(context.Background(), data, "local", "Projects", true, content)().(saveFinishedMsg)
		if msg.err != nil || msg.id != "new-page-task" || !msg.pageCreated || created != "Projects" || appendedPage != "Projects" {
			t.Fatalf("new page save = %+v created=%q appendedPage=%q", msg, created, appendedPage)
		}
	})

	t.Run("nil client", func(t *testing.T) {
		data := Data{Sources: []run.Source{{Name: "local", Backend: sqlite.Backend, Client: nil}}}
		msg := newItemSaveCmd(context.Background(), data, "local", "Inbox", false, content)().(saveFinishedMsg)
		if msg.err == nil || !strings.Contains(msg.err.Error(), `no task source for graph "local"`) {
			t.Fatalf("nil client save = %+v, want source error", msg)
		}
	})

	t.Run("new page create failure without existing page", func(t *testing.T) {
		appendCalls := 0
		client := &modelTestClient{
			createPage: func(context.Context, string) (*graph.Page, error) {
				return nil, errors.New("cannot create page")
			},
			page: func(context.Context, string, string) (*graph.Page, error) {
				return nil, errors.New("page lookup failed")
			},
			appendBlock: func(context.Context, string, string) (*graph.Block, error) {
				appendCalls++
				return &graph.Block{UUID: "unexpected"}, nil
			},
		}
		data := Data{Sources: []run.Source{{Name: "local", Backend: sqlite.Backend, Client: client}}}
		msg := newItemSaveCmd(context.Background(), data, "local", "Projects", true, content)().(saveFinishedMsg)
		if msg.err == nil || !strings.Contains(msg.err.Error(), "cannot create page") {
			t.Fatalf("create failure save = %+v, want create error", msg)
		}
		if appendCalls != 0 || msg.pageCreated {
			t.Fatalf("appendCalls = %d pageCreated = %v, want none/false", appendCalls, msg.pageCreated)
		}
	})

	t.Run("append error after new page", func(t *testing.T) {
		client := &modelTestClient{
			createPage: func(_ context.Context, name string) (*graph.Page, error) {
				return &graph.Page{Name: name}, nil
			},
			appendBlock: func(context.Context, string, string) (*graph.Block, error) {
				return nil, errors.New("append failed")
			},
		}
		data := Data{Sources: []run.Source{{Name: "local", Backend: sqlite.Backend, Client: client}}}
		msg := newItemSaveCmd(context.Background(), data, "local", "Projects", true, content)().(saveFinishedMsg)
		if msg.err == nil || !msg.pageCreated || !strings.Contains(msg.err.Error(), `page "Projects" was created`) || !strings.Contains(msg.err.Error(), "append failed") {
			t.Fatalf("append error save = %+v, want page-created failure", msg)
		}
	})
}

func TestDeleteBlockFromSourceUsesSourceClient(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		var deletedID string
		client := &modelTestClient{delete: func(_ context.Context, id string) error {
			deletedID = id
			return nil
		}}
		data := testData()
		data.GraphOf["task-1"] = "work"
		data.Sources = []run.Source{{Name: "work", Client: client}}
		if err := deleteBlockFromSource(context.Background(), data, "task-1"); err != nil {
			t.Fatalf("deleteBlockFromSource: %v", err)
		}
		if deletedID != "task-1" {
			t.Fatalf("deleted ID = %q, want task-1", deletedID)
		}
	})

	t.Run("error", func(t *testing.T) {
		boom := errors.New("delete failed")
		client := &modelTestClient{delete: func(context.Context, string) error {
			return boom
		}}
		data := testData()
		data.GraphOf["task-1"] = "work"
		data.Sources = []run.Source{{Name: "work", Client: client}}
		if err := deleteBlockFromSource(context.Background(), data, "task-1"); !errors.Is(err, boom) {
			t.Fatalf("deleteBlockFromSource err = %v, want boom", err)
		}
	})

	t.Run("missing source", func(t *testing.T) {
		data := testData()
		data.GraphOf["task-1"] = "work"
		data.Sources = []run.Source{{Name: "other", Client: &modelTestClient{}}}
		err := deleteBlockFromSource(context.Background(), data, "task-1")
		if err == nil || !strings.Contains(err.Error(), `no task source for graph "work"`) {
			t.Fatalf("deleteBlockFromSource err = %v, want source error", err)
		}
	})

	t.Run("nil client", func(t *testing.T) {
		data := testData()
		data.GraphOf["task-1"] = "work"
		data.Sources = []run.Source{{Name: "work", Client: nil}}
		err := deleteBlockFromSource(context.Background(), data, "task-1")
		if err == nil || !strings.Contains(err.Error(), `no task source for graph "work"`) {
			t.Fatalf("deleteBlockFromSource err = %v, want source error", err)
		}
	})
}
