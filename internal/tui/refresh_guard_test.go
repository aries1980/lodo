package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/run"
)

type refreshLoadTestClient struct {
	*loadTestClient
	refreshCalls int
	refreshErr   error
}

func (c *refreshLoadTestClient) Refresh(context.Context) error {
	c.refreshCalls++
	return c.refreshErr
}

func TestLoadRefreshesEachSourceOnceBeforeReading(t *testing.T) {
	work := &refreshLoadTestClient{loadTestClient: &loadTestClient{
		pages: []*graph.Page{{Name: "Inbox"}, {Name: "Today"}},
		trees: map[string][]*graph.Block{
			"Inbox": {loadTestTask("w1", "TODO", "Work task", "30m")},
			"Today": {loadTestTask("w2", "TODO", "Work today", "45m")},
		},
	}}
	family := &refreshLoadTestClient{loadTestClient: &loadTestClient{
		pages: []*graph.Page{{Name: "Home"}},
		trees: map[string][]*graph.Block{
			"Home": {loadTestTask("f1", "TODO", "Family task", "15m")},
		},
	}}
	data, err := Load(t.Context(), loadTestConfig("Time Maps"), []run.Source{
		{Name: "work", Order: 0, Client: work},
		{Name: "family", Order: 1, Client: family},
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(data.Tasks) != 3 {
		t.Fatalf("Tasks = %+v, want 3", data.Tasks)
	}
	if work.refreshCalls != 1 || family.refreshCalls != 1 {
		t.Fatalf("refresh calls = work:%d family:%d, want 1 each", work.refreshCalls, family.refreshCalls)
	}
}

type refreshHookTestClient struct {
	*modelTestClient
	refreshCalls int
	onRefresh    func()
	refreshErr   error
}

func (c *refreshHookTestClient) Refresh(context.Context) error {
	c.refreshCalls++
	if c.refreshErr != nil {
		return c.refreshErr
	}
	if c.onRefresh != nil {
		c.onRefresh()
	}
	return nil
}

func TestLoadRefreshFailureIsReported(t *testing.T) {
	boom := errors.New("refresh offline")
	client := &refreshLoadTestClient{loadTestClient: &loadTestClient{}, refreshErr: boom}
	_, err := Load(t.Context(), loadTestConfig("Time Maps"), []run.Source{{Name: "work", Client: client}})
	if err == nil || !errors.Is(err, boom) || !strings.Contains(err.Error(), "graph work") {
		t.Fatalf("Load err = %v, want wrapped refresh offline", err)
	}
}

func TestFetchBlockContentRefreshesAffectedSourceOnce(t *testing.T) {
	content := "TODO Old\nduration:: 30m"
	client := &refreshHookTestClient{modelTestClient: &modelTestClient{}}
	client.tree = func(context.Context, string, string) ([]*graph.Block, error) {
		return []*graph.Block{{UUID: "task-1", Content: content}}, nil
	}
	client.onRefresh = func() {
		content = "TODO New\nduration:: 60m"
	}
	data := testData()
	data.Sources = []run.Source{{Name: "", Client: client}}

	got, found, err := fetchBlockContent(context.Background(), data, "task-1")
	if err != nil || !found || got != "TODO New\nduration:: 60m" {
		t.Fatalf("fetchBlockContent = (%q, %v, %v), want refreshed New/60m", got, found, err)
	}
	if client.refreshCalls != 1 {
		t.Fatalf("refresh calls = %d, want 1", client.refreshCalls)
	}
}

func TestStaleEditGuardRefreshesBeforeCompare(t *testing.T) {
	remote := "TODO Write the note\nduration:: 30m"
	updates := 0
	client := &refreshHookTestClient{modelTestClient: &modelTestClient{
		update: func(context.Context, string, string) error {
			updates++
			return nil
		},
	}}
	client.tree = func(context.Context, string, string) ([]*graph.Block, error) {
		return []*graph.Block{{UUID: "task-1", Content: remote}}, nil
	}
	client.onRefresh = func() {
		remote = "TODO Write the note\nduration:: 60m"
	}
	data := testData()
	data.Tasks = []model.Task{{ID: "task-1", Text: "Write the note", Duration: 30 * time.Minute}}
	data.GraphOf["task-1"] = ""
	data.Sources = []run.Source{{Name: "", Client: client}}

	m := modelForTest(context.Background(), data, nil)
	path := writeTempTask(t, "TODO Write the note\nduration:: 45m")
	_, cmd := m.Update(editorFinishedMsg{id: "task-1", path: path})
	if cmd == nil {
		t.Fatal("valid edit returned no guarded save command")
	}
	msg := cmd()
	if _, ok := msg.(staleWriteMsg); !ok {
		t.Fatalf("save result = %T, want staleWriteMsg after refreshing external edit", msg)
	}
	if client.refreshCalls != 1 {
		t.Fatalf("refresh calls = %d, want 1", client.refreshCalls)
	}
	if updates != 0 {
		t.Fatalf("update calls = %d, want 0", updates)
	}
}
