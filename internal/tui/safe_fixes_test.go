package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/keep"
	"github.com/aries1980/lodo/internal/parse"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
	"github.com/aries1980/lodo/internal/sqlite"
)

const missingRefID = "99999999-9999-4999-8999-999999999999"

type safeFixTestClient struct {
	mu            sync.Mutex
	pages         []*graph.Page
	trees         map[string][]*graph.Block
	updateCalls   int
	updateIDs     []string
	updateContent []string
	otherWrites   int
}

func (c *safeFixTestClient) Ping(context.Context) error { return nil }
func (c *safeFixTestClient) Pages(context.Context) ([]*graph.Page, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]*graph.Page, 0, len(c.pages))
	for _, p := range c.pages {
		cp := *p
		out = append(out, &cp)
	}
	return out, nil
}
func (c *safeFixTestClient) Page(_ context.Context, _, name string) (*graph.Page, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, p := range c.pages {
		if p.Name == name {
			cp := *p
			return &cp, nil
		}
	}
	return nil, nil
}
func (c *safeFixTestClient) Tree(_ context.Context, _, name string) ([]*graph.Block, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.trees[name], nil
}
func (c *safeFixTestClient) CreatePage(context.Context, string) (*graph.Page, error) {
	return nil, errors.New("unexpected write")
}
func (c *safeFixTestClient) AppendBlock(context.Context, string, string) (*graph.Block, error) {
	c.mu.Lock()
	c.otherWrites++
	c.mu.Unlock()
	return nil, errors.New("unexpected write")
}
func (c *safeFixTestClient) UpdateBlock(_ context.Context, id, content string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.updateCalls++
	c.updateIDs = append(c.updateIDs, id)
	c.updateContent = append(c.updateContent, content)
	for _, tree := range c.trees {
		_ = graph.Walk(tree, func(b *graph.Block) error {
			if b.UUID != id {
				return nil
			}
			b.Content = content
			b.Marker = parse.MarkerFromContent(content)
			props := parse.PropsFromContent(content)
			b.Properties = props
			b.PropsText = props
			return nil
		})
	}
	return nil
}
func (c *safeFixTestClient) DeleteBlock(context.Context, string) error {
	c.mu.Lock()
	c.otherWrites++
	c.mu.Unlock()
	return errors.New("unexpected write")
}
func (c *safeFixTestClient) InsertBlock(context.Context, string, string) (*graph.Block, error) {
	c.mu.Lock()
	c.otherWrites++
	c.mu.Unlock()
	return nil, errors.New("unexpected write")
}
func (c *safeFixTestClient) SetBlockProperty(context.Context, string, string, any) error {
	c.mu.Lock()
	c.otherWrites++
	c.mu.Unlock()
	return errors.New("unexpected write")
}

func safeFixData(t *testing.T) (Data, *safeFixTestClient, func(context.Context) (Data, error)) {
	t.Helper()
	client := &safeFixTestClient{
		pages: []*graph.Page{
			{Name: "Inbox", UUID: "page-inbox"},
			{Name: "Work", UUID: "page-work"},
			{Name: "Time Maps", UUID: "page-maps"},
		},
		trees: map[string][]*graph.Block{
			"Inbox": {
				{UUID: "book", Content: "TODO Book train", Marker: "TODO"},
			},
			"Work": {
				{
					UUID:       "dependent",
					Content:    "TODO Dependent work\nduration:: 30m\ndepends:: ((" + missingRefID + "))",
					Marker:     "TODO",
					Properties: map[string]any{"duration": "30m", "depends": "((" + missingRefID + "))"},
				},
				{UUID: missingRefID, Content: "TODO Missing ref note"},
			},
			"Time Maps": {
				{
					UUID:       "map-deep",
					Content:    "Deep Work",
					Properties: map[string]any{"default": true},
					Children:   []*graph.Block{{UUID: "w-1", Content: "Mon-Fri 09:00-12:00"}},
				},
			},
		},
	}
	cfg := loadTestConfig("Time Maps")
	sources := []run.Source{{Name: "personal", Backend: sqlite.Backend, Client: client}}
	data, err := Load(t.Context(), cfg, sources)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	reload := func(ctx context.Context) (Data, error) {
		return Load(ctx, cfg, sources)
	}
	return data, client, reload
}

func settleSafeFix(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	for step := 0; step < 24; step++ {
		next, cmd := m.Update(msg)
		m = next.(Model)
		if cmd == nil {
			return m
		}
		msg = cmd()
		if msg == nil {
			return m
		}
		if _, ok := msg.(tea.QuitMsg); ok {
			return m
		}
		if _, ok := msg.(tea.BatchMsg); ok {
			t.Fatal("unexpected batch command")
		}
	}
	t.Fatal("TUI command chain did not settle")
	return m
}

func issueIndexByKind(data Data, kind string) int {
	for i, issue := range data.Issues {
		if issue.Kind == kind {
			return i
		}
	}
	return -1
}

func TestDurationlessTodoCorrectedOnceRefreshesCountAndNearestSelection(t *testing.T) {
	data, client, reload := safeFixData(t)
	if len(data.Issues) != 2 {
		t.Fatalf("issues = %+v, want durationless TODO and dependency issues", data.Issues)
	}
	m := modelForTest(t.Context(), data, reload)
	m = settleSafeFix(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m = settleSafeFix(t, m, runeKey('i'))
	if m.state != stateIssues || m.issueSelected != 0 {
		t.Fatalf("issues state=%v selected=%d, want stateIssues 0", m.state, m.issueSelected)
	}
	if !strings.Contains(m.View().Content, "e: edit") {
		t.Fatalf("editable durationless TODO issue does not offer e: edit:\n%s", m.View().Content)
	}

	editorCalls := 0
	editorID := ""
	editorContent := ""
	path := writeTempTask(t, "TODO Book train\nduration:: 30m")
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		editorCalls++
		editorID = req.id
		editorContent = req.content
		return path, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: path, create: req.create}
		}
	}
	m = settleSafeFix(t, m, runeKey('e'))
	if editorCalls != 1 || editorID != "book" {
		t.Fatalf("editor calls=%d id=%q content=%q, want one edit of book", editorCalls, editorID, editorContent)
	}
	if editorContent != "TODO Book train" {
		t.Fatalf("editor content = %q, want durationless TODO block", editorContent)
	}
	if client.updateCalls != 1 || len(client.updateIDs) != 1 || client.updateIDs[0] != "book" {
		t.Fatalf("update calls=%d ids=%v, want exactly one update of book", client.updateCalls, client.updateIDs)
	}
	if client.otherWrites != 0 {
		t.Fatalf("other writes = %d, want none", client.otherWrites)
	}
	if !strings.Contains(client.updateContent[0], "duration:: 30m") {
		t.Fatalf("saved content = %q, want duration added", client.updateContent[0])
	}
	if m.state != stateIssues {
		t.Fatalf("state after repair = %v, want issues list", m.state)
	}
	if len(m.data.Issues) != 1 || m.data.Issues[0].Kind != resolve.IssueUnknownDependency {
		t.Fatalf("refreshed issues = %+v, want only unknown-dependency", m.data.Issues)
	}
	if m.issueSelected != 0 {
		t.Fatalf("selected issue after repair = %d, want nearest remaining issue 0", m.issueSelected)
	}
	view := m.View().Content
	for _, want := range []string{"1 issue", "Dependent work", "unknown-dependency"} {
		if !strings.Contains(view, want) {
			t.Fatalf("repaired issues view missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "Book train") {
		t.Fatalf("repaired durationless TODO still listed as an issue:\n%s", view)
	}
	if task, ok := m.taskByID("book"); !ok || task.Duration != 30*time.Minute {
		t.Fatalf("book task after reload = %+v ok=%v, want 30m Task", task, ok)
	}
}

func TestDependencyErrorOpensReferringBlock(t *testing.T) {
	data, client, reload := safeFixData(t)
	depIndex := issueIndexByKind(data, resolve.IssueUnknownDependency)
	if depIndex < 0 {
		t.Fatalf("issues = %+v, missing unknown-dependency", data.Issues)
	}
	m := modelForTest(t.Context(), data, reload)
	m = settleSafeFix(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m = settleSafeFix(t, m, runeKey('i'))
	for i := 0; i < depIndex; i++ {
		m = settleSafeFix(t, m, runeKey('j'))
	}
	if m.issueSelected != depIndex {
		t.Fatalf("selected issue = %d, want dependency issue %d", m.issueSelected, depIndex)
	}

	editorID := ""
	editorContent := ""
	path := writeTempTask(t, "TODO Dependent work\nduration:: 30m")
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		editorID = req.id
		editorContent = req.content
		return path, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: path, create: req.create}
		}
	}
	m = settleSafeFix(t, m, runeKey('e'))
	if editorID != "dependent" {
		t.Fatalf("dependency issue opened editor for %q, want referring block dependent", editorID)
	}
	if editorID == missingRefID || !strings.Contains(editorContent, "depends:: (("+missingRefID+"))") {
		t.Fatalf("dependency issue editor content = %q for %q, want referring block", editorContent, editorID)
	}
	if client.updateCalls != 1 || client.updateIDs[0] != "dependent" {
		t.Fatalf("updates = %d %v, want one update of dependent", client.updateCalls, client.updateIDs)
	}
	if m.state != stateIssues || len(m.data.Issues) != 1 || m.data.Issues[0].Kind != resolve.IssueMissingDuration {
		t.Fatalf("after dependency repair state=%v issues=%+v, want issues with book missing duration", m.state, m.data.Issues)
	}
	if m.issueSelected != 0 {
		t.Fatalf("selected issue after repair = %d, want nearest issue 0", m.issueSelected)
	}
}

func TestNoWriteTargetInferredFromProse(t *testing.T) {
	data, _, _ := safeFixData(t)
	data.Issues = []resolve.Issue{{
		Kind:    resolve.IssueUnknownDependency,
		Context: "page Work, block dependent",
		Detail:  "depends:: ((" + missingRefID + ")) references no Task and no DONE/CANCELLED block; the dependent is blocked until it is fixed",
	}}
	m := modelForTest(t.Context(), data, nil)
	m = settleSafeFix(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m = settleSafeFix(t, m, runeKey('i'))
	editorCalls := 0
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		editorCalls++
		return "", func() tea.Msg { return editorFinishedMsg{id: req.id} }
	}
	if strings.Contains(m.View().Content, "e: edit") {
		t.Fatalf("issue without internal target offered e: edit:\n%s", m.View().Content)
	}
	m = settleSafeFix(t, m, runeKey('e'))
	if editorCalls != 0 || m.state != stateIssues {
		t.Fatalf("e with prose-only ids: calls=%d state=%v, want no editor and stay issues", editorCalls, m.state)
	}
	m = settleSafeFix(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.state != stateIssueDetail {
		t.Fatalf("state after enter = %v, want detail", m.state)
	}
	if strings.Contains(m.View().Content, "e: edit") {
		t.Fatalf("detail without internal target offered e: edit:\n%s", m.View().Content)
	}
	m = settleSafeFix(t, m, runeKey('e'))
	if editorCalls != 0 || m.state != stateIssueDetail {
		t.Fatalf("detail e with prose-only ids: calls=%d state=%v, want no editor", editorCalls, m.state)
	}
}

func TestEditEligibilityRequiresWritableTodoOrTaskTarget(t *testing.T) {
	data, _, _ := safeFixData(t)
	bookIssue := resolve.Issue{
		Kind:    resolve.IssueMissingDuration,
		Context: "graph personal, page Inbox, block book",
		Detail:  `"Book train" has no duration::`,
		Target:  &resolve.IssueTarget{Source: "personal", Page: "Inbox", Block: "book"},
	}
	dependentIssue := resolve.Issue{
		Kind:    resolve.IssueUnknownDependency,
		Context: "graph personal, task dependent",
		Detail:  "depends:: ((" + missingRefID + ")) references no Task",
		Target:  &resolve.IssueTarget{Source: "personal", Page: "Work", Block: "dependent"},
	}
	cases := []struct {
		name  string
		data  func() Data
		issue resolve.Issue
		want  bool
	}{
		{name: "durationless TODO block", data: func() Data { return data }, issue: bookIssue, want: true},
		{name: "resolved task", data: func() Data { return data }, issue: dependentIssue, want: true},
		{name: "nil target", data: func() Data { return data }, issue: resolve.Issue{Kind: resolve.IssueUnknownDependency, Context: "page Work, block book", Detail: "((book))"}, want: false},
		{name: "page-level kind with target", data: func() Data { return data }, issue: resolve.Issue{Kind: resolve.IssueMissingTimeMapsPage, Context: "page Time Maps", Detail: "missing", Target: bookIssue.Target}, want: false},
		{name: "missing block id kind", data: func() Data { return data }, issue: resolve.Issue{Kind: resolve.IssueMissingBlockID, Context: "page Inbox", Detail: "no id", Target: bookIssue.Target}, want: false},
		{name: "missing block", data: func() Data { return data }, issue: resolve.Issue{Kind: resolve.IssueMissingDuration, Context: "ctx", Detail: "detail", Target: &resolve.IssueTarget{Source: "personal", Page: "Inbox", Block: "gone"}}, want: false},
		{name: "wrong page", data: func() Data { return data }, issue: resolve.Issue{Kind: resolve.IssueMissingDuration, Context: "ctx", Detail: "detail", Target: &resolve.IssueTarget{Source: "personal", Page: "Work", Block: "book"}}, want: false},
		{name: "unknown source", data: func() Data { return data }, issue: resolve.Issue{Kind: resolve.IssueMissingDuration, Context: "ctx", Detail: "detail", Target: &resolve.IssueTarget{Source: "other", Page: "Inbox", Block: "book"}}, want: false},
		{name: "non-writable backend", data: func() Data {
			d := data
			d.Sources = append([]run.Source(nil), data.Sources...)
			d.Sources[0].Backend = keep.BackendWorkspace
			return d
		}, issue: bookIssue, want: false},
		{name: "finished block", data: func() Data {
			d := data
			done := &graph.Block{UUID: "done", Content: "DONE Finished", Marker: "DONE"}
			input := d.Inputs["personal"]
			input.Trees = map[string][]*graph.Block{
				"Inbox":     append(append([]*graph.Block(nil), input.Trees["Inbox"]...), done),
				"Work":      input.Trees["Work"],
				"Time Maps": input.Trees["Time Maps"],
			}
			d.Inputs = map[string]resolve.Input{"personal": input}
			d.Blocks = map[string]*graph.Block{}
			for key, block := range data.Blocks {
				d.Blocks[key] = block
			}
			d.Blocks["done"] = done
			d.PageOf = map[string]string{}
			for key, page := range data.PageOf {
				d.PageOf[key] = page
			}
			d.PageOf["done"] = "Inbox"
			d.GraphOf = map[string]string{}
			for key, graphName := range data.GraphOf {
				d.GraphOf[key] = graphName
			}
			d.GraphOf["done"] = "personal"
			return d
		}, issue: resolve.Issue{Kind: resolve.IssueUnknownProperty, Context: "ctx", Detail: "detail", Target: &resolve.IssueTarget{Source: "personal", Page: "Inbox", Block: "done"}}, want: false},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			d := tt.data()
			id, ok := issueEditTarget(&d, tt.issue)
			if ok != tt.want {
				t.Fatalf("issueEditTarget = (%q, %v), want ok=%v", id, ok, tt.want)
			}
			if ok && id == "" {
				t.Fatal("eligible target returned empty edit id")
			}
		})
	}
}

func TestPageLevelMissingIDAndTimeMapsIssuesAreGuidanceOnly(t *testing.T) {
	data, _, _ := safeFixData(t)
	data.Issues = []resolve.Issue{
		{Kind: resolve.IssueMissingBlockID, Context: "graph personal, page Inbox", Detail: "no UUID"},
		{Kind: resolve.IssueMissingTimeMapsPage, Context: "graph personal, page Time Maps", Detail: "no page"},
		{Kind: resolve.IssueDefaultMapCount, Context: "graph personal, page Time Maps", Detail: "no default"},
		{Kind: resolve.IssueBadWindow, Context: "graph personal, page Time Maps, block w-1", Detail: "bad window"},
	}
	m := modelForTest(t.Context(), data, nil)
	m = settleSafeFix(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m = settleSafeFix(t, m, runeKey('i'))
	editorCalls := 0
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		editorCalls++
		return "", func() tea.Msg { return editorFinishedMsg{id: req.id} }
	}
	if strings.Contains(m.View().Content, "e: edit") {
		t.Fatalf("guidance-only issues offered e: edit:\n%s", m.View().Content)
	}
	for range data.Issues {
		m = settleSafeFix(t, m, runeKey('e'))
		m = settleSafeFix(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
		detail := m.View().Content
		if !strings.Contains(detail, "Guidance:") {
			t.Fatalf("guidance-only detail missing guidance:\n%s", detail)
		}
		if strings.Contains(detail, "e: edit") {
			t.Fatalf("guidance-only detail offered e: edit:\n%s", detail)
		}
		m = settleSafeFix(t, m, runeKey('e'))
		m = settleSafeFix(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
		m = settleSafeFix(t, m, runeKey('j'))
	}
	if editorCalls != 0 {
		t.Fatalf("guidance-only issues opened editor %d times", editorCalls)
	}
}
