package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/logseq"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
)

func issuesScreenData() Data {
	data := listTestData()
	data.Sources = []run.Source{
		{Name: "personal", Backend: "sqlite"},
		{Name: "work", Backend: "logseq"},
	}
	data.Blocks["book"] = &graph.Block{
		UUID:    "book",
		Content: "TODO Book train",
		Marker:  "TODO",
	}
	data.PageOf["book"] = "Inbox"
	data.GraphOf["book"] = "personal"
	data.Issues = []resolve.Issue{
		{
			Kind:    resolve.IssueMissingDuration,
			Context: "graph personal, page Inbox, block book",
			Detail:  `"Book train" has no duration::, so it is not scheduled; a TODO becomes a Task only with an explicit duration (ADR 0004)`,
		},
		{
			Kind:    resolve.IssueUnknownTimeMap,
			Context: "graph work, task t2",
			Detail:  `time-map:: nope references no Time Map defined on "Time Maps"`,
		},
		{
			Kind:    resolve.IssueUnknownProperty,
			Context: "graph personal, page Inbox, block book",
			Detail:  `"custom" is not a property lodo reads. Value "keep" is left alone.`,
		},
	}
	return data
}

func issuesScreenPress(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	next, cmd := m.Update(msg)
	got := next.(Model)
	if cmd != nil {
		// Key browsing must not schedule any work.
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Fatalf("unexpected command while browsing issues with %T", msg)
		}
	}
	return got
}

func TestIssuesOpenWithZeroTasksAndShowMetadata(t *testing.T) {
	data := issuesScreenData()
	data.Tasks = nil
	m := modelForTest(context.Background(), data, nil)
	m = issuesScreenPress(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if view := m.View().Content; !strings.Contains(view, "No tasks loaded.") || !strings.Contains(view, "i: 3 issues") {
		t.Fatalf("zero-task list does not offer issues:\n%s", view)
	}

	m = issuesScreenPress(t, m, runeKey('i'))
	if m.state != stateIssues {
		t.Fatalf("state after i = %v, want issues", m.state)
	}
	view := m.View().Content
	assertViewFits(t, view, 80, 24)
	header := strings.Split(view, "\n")[0]
	for _, want := range []string{"Issues", "3 issues"} {
		if !strings.Contains(header, want) {
			t.Fatalf("issues header missing %q: %q", want, header)
		}
	}
	for _, want := range []string{
		"Book train", "todo-missing-duration", "No duration",
		"personal", "Inbox", "excluded",
		"unknown-time-map", "Beta report", "work", "Home", "warning",
		"unknown-property",
		`"custom" is not a property lodo reads`,
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("issues view missing %q:\n%s", want, view)
		}
	}
	if !strings.Contains(view, "> ") {
		t.Fatalf("issues view does not mark a selected row:\n%s", view)
	}
}

func TestIssuesScrollableEvenWithManyEntries(t *testing.T) {
	data := issuesScreenData()
	for i := 0; i < 30; i++ {
		data.Issues = append(data.Issues, resolve.Issue{
			Kind:    resolve.IssueUnknownTimeMap,
			Context: "graph work, task t2",
			Detail:  "time-map:: nope references no Time Map",
		})
	}
	m := modelForTest(context.Background(), data, nil)
	m = issuesScreenPress(t, m, tea.WindowSizeMsg{Width: 60, Height: 10})
	m = issuesScreenPress(t, m, runeKey('i'))
	if m.issuesViewport.YOffset() != 0 {
		t.Fatalf("initial issue offset = %d, want 0", m.issuesViewport.YOffset())
	}
	before := m.View().Content
	m = issuesScreenPress(t, m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	if m.issuesViewport.YOffset() == 0 {
		t.Fatalf("pgdown did not scroll issues:\n%s", m.View().Content)
	}
	if m.View().Content == before {
		t.Fatal("issue view did not change after scrolling")
	}
	assertViewFits(t, m.View().Content, 60, 10)
}

func TestIssuesNoIssuesIsExplicit(t *testing.T) {
	m := modelForTest(context.Background(), listTestData(), nil)
	m = issuesScreenPress(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m = issuesScreenPress(t, m, runeKey('i'))
	if m.state != stateIssues {
		t.Fatalf("i with zero issues left state %v, want issues screen", m.state)
	}
	view := m.View().Content
	for _, want := range []string{"Issues", "0 issues", "No graph issues."} {
		if !strings.Contains(view, want) {
			t.Fatalf("empty issues view missing %q:\n%s", want, view)
		}
	}
	m = issuesScreenPress(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.state != stateList {
		t.Fatalf("esc from empty issues = %v, want list", m.state)
	}
}

func TestIssueFilterIndependentAndNoMatches(t *testing.T) {
	data := issuesScreenData()
	m := modelForTest(context.Background(), data, nil)
	m = issuesScreenPress(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})

	// Put the task list into a distinctive state that issues must not touch.
	m = issuesScreenPress(t, m, runeKey('j'))
	m = issuesScreenPress(t, m, runeKey('/'))
	for _, r := range "report" {
		m = issuesScreenPress(t, m, runeKey(r))
	}
	m = issuesScreenPress(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	m = issuesScreenPress(t, m, runeKey('s'))
	m = issuesScreenPress(t, m, runeKey('s'))
	beforeFilter := m.listFilter
	beforeSort := m.sortMode
	beforeCursor := m.table.Cursor()
	beforeSelected := m.selectedID
	if beforeFilter != "report" || beforeSort != sortPriority || beforeSelected != "t2" {
		t.Fatalf("precondition task list: filter=%q sort=%v selected=%q cursor=%d", beforeFilter, beforeSort, beforeSelected, beforeCursor)
	}

	m = issuesScreenPress(t, m, runeKey('i'))
	m = issuesScreenPress(t, m, runeKey('/'))
	for _, r := range "duration" {
		m = issuesScreenPress(t, m, runeKey(r))
	}
	if m.state != stateIssues || !m.issueFiltering {
		t.Fatalf("issue filtering state: state=%v filtering=%v", m.state, m.issueFiltering)
	}
	view := m.View().Content
	for _, want := range []string{"Issues", "1 of 3", "/duration", "Book train", "todo-missing-duration"} {
		if !strings.Contains(view, want) && !strings.Contains(strings.Split(view, "\n")[0], want) {
			t.Fatalf("filtered issues view missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "unknown-time-map") || strings.Contains(view, "unknown-property") {
		t.Fatalf("issue filter did not hide non-matching issues:\n%s", view)
	}
	footer := lastViewLine(view)
	for _, want := range []string{"enter: apply", "esc: clear", "ctrl+u: reset"} {
		if !strings.Contains(footer, want) {
			t.Fatalf("issue filter footer missing %q: %q", want, footer)
		}
	}
	if m.listFilter != beforeFilter || m.sortMode != beforeSort || m.selectedID != beforeSelected || m.table.Cursor() != beforeCursor {
		t.Fatalf("issue filtering changed task list: filter=%q sort=%v selected=%q cursor=%d",
			m.listFilter, m.sortMode, m.selectedID, m.table.Cursor())
	}

	m = issuesScreenPress(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	view = m.View().Content
	if !strings.Contains(strings.Split(view, "\n")[0], "/duration") || !strings.Contains(view, "1 of 3") {
		t.Fatalf("applied issue filter missing from header:\n%s", view)
	}
	if m.issueFiltering {
		t.Fatal("enter did not finish issue filtering")
	}

	// No matches explicit while editing and after apply.
	m = issuesScreenPress(t, m, runeKey('/'))
	for _, r := range "zzzz" {
		m = issuesScreenPress(t, m, runeKey(r))
	}
	view = m.View().Content
	for _, want := range []string{"No issues match the current filter.", "Esc: clear filter"} {
		if !strings.Contains(view, want) {
			t.Fatalf("no-match issues view missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "Book train") {
		t.Fatalf("no-match issues view still shows issues:\n%s", view)
	}
	m = issuesScreenPress(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.state != stateIssues || m.issueFilter != "" || m.issueFiltering {
		t.Fatalf("esc during issue filtering: state=%v filter=%q filtering=%v", m.state, m.issueFilter, m.issueFiltering)
	}
	view = m.View().Content
	if !strings.Contains(view, "Book train") || !strings.Contains(view, "3 issues") {
		t.Fatalf("clearing issue filter did not restore issues:\n%s", view)
	}

	m = issuesScreenPress(t, m, runeKey('/'))
	for _, r := range "zzzz" {
		m = issuesScreenPress(t, m, runeKey(r))
	}
	m = issuesScreenPress(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	view = m.View().Content
	if !strings.Contains(view, "No issues match the current filter.") || !strings.Contains(view, "0 of 3") {
		t.Fatalf("applied no-match issues view:\n%s", view)
	}
	m = issuesScreenPress(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.state != stateIssues || m.issueFilter != "" {
		t.Fatalf("esc on applied no-match did not clear filter: state=%v filter=%q", m.state, m.issueFilter)
	}
	m = issuesScreenPress(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.state != stateList {
		t.Fatalf("second esc did not return to list: state=%v", m.state)
	}
	if m.listFilter != beforeFilter || m.sortMode != beforeSort || m.selectedID != beforeSelected || m.table.Cursor() != beforeCursor {
		t.Fatalf("returning from issues changed task list: filter=%q sort=%v selected=%q cursor=%d",
			m.listFilter, m.sortMode, m.selectedID, m.table.Cursor())
	}
}

func TestIssueDetailAndStateRestoration(t *testing.T) {
	data := issuesScreenData()
	for i := 0; i < 24; i++ {
		data.Issues = append(data.Issues, resolve.Issue{
			Kind:    resolve.IssueUnknownTimeMap,
			Context: "graph work, task t2",
			Detail:  "time-map:: nope references no Time Map",
		})
	}
	m := modelForTest(context.Background(), data, nil)
	m = issuesScreenPress(t, m, tea.WindowSizeMsg{Width: 70, Height: 12})
	m = issuesScreenPress(t, m, runeKey('j'))
	m = issuesScreenPress(t, m, runeKey('s'))
	m = issuesScreenPress(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	m = issuesScreenPress(t, m, runeKey('j'))
	m = issuesScreenPress(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
	beforeFilter := m.listFilter
	beforeSort := m.sortMode
	beforeSelected := m.selectedID
	beforeCursor := m.table.Cursor()

	m = issuesScreenPress(t, m, runeKey('i'))
	m = issuesScreenPress(t, m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	issueOffset := m.issuesViewport.YOffset()
	if issueOffset == 0 {
		t.Fatal("issue list did not scroll before opening detail")
	}
	// Select an issue with full detail and open it.
	m = issuesScreenPress(t, m, tea.KeyPressMsg{Code: tea.KeyHome})
	m = issuesScreenPress(t, m, runeKey('j'))
	m = issuesScreenPress(t, m, runeKey('j'))
	m = issuesScreenPress(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.state != stateIssueDetail {
		t.Fatalf("enter on issue: state=%v, want detail", m.state)
	}
	detail := m.View().Content
	assertViewFits(t, detail, 70, 12)
	for _, want := range []string{
		"Issue", "unknown-property", "warning",
		"Source: personal", "Page: Inbox",
		`"custom" is not a property lodo reads`,
		"Guidance:",
	} {
		if !strings.Contains(detail, want) {
			t.Fatalf("issue detail missing %q:\n%s", want, detail)
		}
	}
	if !strings.Contains(lastViewLine(detail), "esc/q: back to issues") {
		t.Fatalf("issue detail footer missing back action: %q", lastViewLine(detail))
	}

	// Detail Esc restores issue selection, filter and scroll state.
	offsetBeforeDetail := m.issuesViewport.YOffset()
	m = issuesScreenPress(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.state != stateIssues {
		t.Fatalf("esc from detail = %v, want issues", m.state)
	}
	if got := m.issuesViewport.YOffset(); got != offsetBeforeDetail {
		t.Fatalf("issue detail changed list scroll: offset=%d want %d", got, offsetBeforeDetail)
	}
	view := m.View().Content
	if !strings.Contains(view, "> ") || !strings.Contains(view, "unknown-property") {
		t.Fatalf("issue selection not restored after detail:\n%s", view)
	}

	// Returning to the task list restores its selection, filter, sort and cursor.
	m = issuesScreenPress(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.state != stateList {
		t.Fatalf("esc from issues = %v, want list", m.state)
	}
	if m.listFilter != beforeFilter || m.sortMode != beforeSort || m.selectedID != beforeSelected || m.table.Cursor() != beforeCursor {
		t.Fatalf("task list state not restored: filter=%q/%q sort=%v/%v selected=%q/%q cursor=%d/%d",
			m.listFilter, beforeFilter, m.sortMode, beforeSort, m.selectedID, beforeSelected, m.table.Cursor(), beforeCursor)
	}
}

type countingGraphClient struct {
	reads  int
	writes int
}

func (c *countingGraphClient) Ping(context.Context) error { return nil }
func (c *countingGraphClient) Pages(context.Context) ([]*graph.Page, error) {
	c.reads++
	return nil, nil
}
func (c *countingGraphClient) Page(context.Context, string, string) (*graph.Page, error) {
	c.reads++
	return nil, nil
}
func (c *countingGraphClient) Tree(context.Context, string, string) ([]*graph.Block, error) {
	c.reads++
	return nil, nil
}
func (c *countingGraphClient) CreatePage(context.Context, string) (*graph.Page, error) {
	c.writes++
	return nil, errors.New("unexpected write")
}
func (c *countingGraphClient) AppendBlock(context.Context, string, string) (*graph.Block, error) {
	c.writes++
	return nil, errors.New("unexpected write")
}
func (c *countingGraphClient) UpdateBlock(context.Context, string, string) error {
	c.writes++
	return errors.New("unexpected write")
}
func (c *countingGraphClient) DeleteBlock(context.Context, string) error {
	c.writes++
	return errors.New("unexpected write")
}
func (c *countingGraphClient) InsertBlock(context.Context, string, string) (*graph.Block, error) {
	c.writes++
	return nil, errors.New("unexpected write")
}
func (c *countingGraphClient) SetBlockProperty(context.Context, string, string, any) error {
	c.writes++
	return errors.New("unexpected write")
}

func TestBrowsingIssuesDoesNoIOOrWrites(t *testing.T) {
	data := issuesScreenData()
	client := &countingGraphClient{}
	data.Sources = []run.Source{{Name: "personal", Backend: "sqlite", Client: client}}
	reloadCalls := 0
	m := modelForTest(context.Background(), data, func(context.Context) (Data, error) {
		reloadCalls++
		return Data{}, errors.New("unexpected reload")
	})
	m = issuesScreenPress(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m = issuesScreenPress(t, m, runeKey('i'))
	m = issuesScreenPress(t, m, runeKey('j'))
	m = issuesScreenPress(t, m, runeKey('/'))
	for _, r := range "unknown" {
		m = issuesScreenPress(t, m, runeKey(r))
	}
	m = issuesScreenPress(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	m = issuesScreenPress(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.state != stateIssueDetail {
		t.Fatalf("state after enter = %v, want detail", m.state)
	}
	m = issuesScreenPress(t, m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	m = issuesScreenPress(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
	m = issuesScreenPress(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.state != stateList {
		t.Fatalf("state after browsing = %v, want list", m.state)
	}
	if client.reads != 0 || client.writes != 0 || reloadCalls != 0 {
		t.Fatalf("browsing issues did I/O: reads=%d writes=%d reloads=%d", client.reads, client.writes, reloadCalls)
	}
}

type loadingGraphClient struct {
	mu     sync.Mutex
	pages  []*graph.Page
	trees  map[string][]*graph.Block
	reads  int
	writes int
}

func (c *loadingGraphClient) Ping(context.Context) error { return nil }
func (c *loadingGraphClient) Pages(context.Context) ([]*graph.Page, error) {
	c.mu.Lock()
	c.reads++
	c.mu.Unlock()
	return c.pages, nil
}
func (c *loadingGraphClient) Page(_ context.Context, _, name string) (*graph.Page, error) {
	c.mu.Lock()
	c.reads++
	c.mu.Unlock()
	for _, p := range c.pages {
		if p.Name == name {
			return p, nil
		}
	}
	return nil, nil
}
func (c *loadingGraphClient) Tree(_ context.Context, _, name string) ([]*graph.Block, error) {
	c.mu.Lock()
	c.reads++
	c.mu.Unlock()
	return c.trees[name], nil
}
func (c *loadingGraphClient) CreatePage(context.Context, string) (*graph.Page, error) {
	c.mu.Lock()
	c.writes++
	c.mu.Unlock()
	return nil, errors.New("unexpected write")
}
func (c *loadingGraphClient) AppendBlock(context.Context, string, string) (*graph.Block, error) {
	c.mu.Lock()
	c.writes++
	c.mu.Unlock()
	return nil, errors.New("unexpected write")
}
func (c *loadingGraphClient) UpdateBlock(context.Context, string, string) error {
	c.mu.Lock()
	c.writes++
	c.mu.Unlock()
	return errors.New("unexpected write")
}
func (c *loadingGraphClient) DeleteBlock(context.Context, string) error {
	c.mu.Lock()
	c.writes++
	c.mu.Unlock()
	return errors.New("unexpected write")
}
func (c *loadingGraphClient) InsertBlock(context.Context, string, string) (*graph.Block, error) {
	c.mu.Lock()
	c.writes++
	c.mu.Unlock()
	return nil, errors.New("unexpected write")
}
func (c *loadingGraphClient) SetBlockProperty(context.Context, string, string, any) error {
	c.mu.Lock()
	c.writes++
	c.mu.Unlock()
	return errors.New("unexpected write")
}

func TestDurationlessTODOLocatedAndLeftAloneWithZeroWrites(t *testing.T) {
	client := &loadingGraphClient{
		pages: []*graph.Page{{Name: "Inbox"}, {Name: "Time Maps"}},
		trees: map[string][]*graph.Block{
			"Time Maps": {loadTestMap("map-deep", "Deep Work", true, "Mon-Fri 09:00-12:00")},
			"Inbox": {
				{UUID: "book", Content: "TODO Book train", Marker: "TODO"},
			},
		},
	}
	data, err := Load(t.Context(), loadTestConfig("Time Maps"), []run.Source{{
		Name: "personal", Backend: logseq.BackendFile, Client: client,
	}})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(data.Tasks) != 0 {
		t.Fatalf("durationless TODO resolved as tasks: %+v", data.Tasks)
	}
	found := false
	for _, is := range data.Issues {
		if is.Kind == resolve.IssueMissingDuration {
			found = true
		}
	}
	if !found {
		t.Fatalf("durationless TODO missing todo-missing-duration issue: %+v", data.Issues)
	}
	client.reads, client.writes = 0, 0
	m := modelForTest(context.Background(), data, nil)
	m = issuesScreenPress(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m = issuesScreenPress(t, m, runeKey('i'))
	view := m.View().Content
	for _, want := range []string{"Book train", "todo-missing-duration", "excluded", "No duration", "personal", "Inbox"} {
		if !strings.Contains(view, want) {
			t.Fatalf("issues view missing durationless TODO metadata %q:\n%s", want, view)
		}
	}
	m = issuesScreenPress(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	detail := m.View().Content
	for _, want := range []string{"Book train", "duration::", "Keep as a note"} {
		if !strings.Contains(detail, want) {
			t.Fatalf("durationless TODO detail missing %q:\n%s", want, detail)
		}
	}
	m = issuesScreenPress(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
	m = issuesScreenPress(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.state != stateList {
		t.Fatalf("state after leaving issues = %v, want list", m.state)
	}
	if client.reads != 0 || client.writes != 0 {
		t.Fatalf("opening/browsing durationless TODO did I/O: reads=%d writes=%d", client.reads, client.writes)
	}
	if got := data.Blocks["book"].Content; got != "TODO Book train" {
		t.Fatalf("durationless TODO content changed: %q", got)
	}
	if len(data.Tasks) != 0 {
		t.Fatalf("durationless TODO became a task: %+v", data.Tasks)
	}
}
