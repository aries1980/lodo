package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aries1980/lodo/internal/config"
	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/parse"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
)

type loadTestClient struct {
	pages    []*graph.Page
	trees    map[string][]*graph.Block
	props    map[string]map[string]any
	pagesErr error
	treeErr  error
	pageErr  error
}

func (c *loadTestClient) Ping(context.Context) error { return nil }

func (c *loadTestClient) Pages(context.Context) ([]*graph.Page, error) {
	if c.pagesErr != nil {
		return nil, c.pagesErr
	}
	out := make([]*graph.Page, 0, len(c.pages))
	for _, p := range c.pages {
		cp := *p
		out = append(out, &cp)
	}
	return out, nil
}

func (c *loadTestClient) Page(_ context.Context, _, name string) (*graph.Page, error) {
	if c.pageErr != nil {
		return nil, c.pageErr
	}
	return &graph.Page{Name: name, Properties: c.props[name]}, nil
}

func (c *loadTestClient) Tree(_ context.Context, _, name string) ([]*graph.Block, error) {
	if c.treeErr != nil {
		return nil, c.treeErr
	}
	return c.trees[name], nil
}

func (c *loadTestClient) CreatePage(context.Context, string) (*graph.Page, error) {
	return nil, errors.New("loadTestClient: writes unsupported")
}

func (c *loadTestClient) AppendBlock(context.Context, string, string) (*graph.Block, error) {
	return nil, errors.New("loadTestClient: writes unsupported")
}

func (c *loadTestClient) UpdateBlock(context.Context, string, string) error {
	return errors.New("loadTestClient: writes unsupported")
}

func (c *loadTestClient) DeleteBlock(context.Context, string) error {
	return errors.New("loadTestClient: writes unsupported")
}

func (c *loadTestClient) InsertBlock(context.Context, string, string) (*graph.Block, error) {
	return nil, errors.New("loadTestClient: writes unsupported")
}

func (c *loadTestClient) SetBlockProperty(context.Context, string, string, any) error {
	return errors.New("loadTestClient: writes unsupported")
}

func loadTestConfig(timeMapsPage string) config.Config {
	return config.Config{
		Logseq:     config.Logseq{TimeMapsPage: timeMapsPage},
		Scheduling: config.Scheduling{Timezone: "UTC"},
		TUI:        config.TUI{NewTaskTemplate: "TODO \nduration:: 25m\n"},
	}
}

func loadTestTask(uuid, marker, text, duration string, extra ...string) *graph.Block {
	content := marker + " " + text + "\nduration:: " + duration
	props := map[string]any{"duration": duration}
	for _, line := range extra {
		content += "\n" + line
		if key, value, ok := parse.CutPropLine(line); ok {
			props[parse.NormalizePropKey(key)] = value
		}
	}
	return &graph.Block{
		UUID:       uuid,
		Content:    content,
		Marker:     marker,
		Properties: props,
	}
}

func loadTestMap(uuid, name string, defaultMap bool, windows ...string) *graph.Block {
	children := make([]*graph.Block, 0, len(windows))
	for i, window := range windows {
		children = append(children, &graph.Block{UUID: name + "-window-" + string(rune('a'+i)), Content: window})
	}
	props := map[string]any{}
	if defaultMap {
		props["default"] = true
	}
	return &graph.Block{UUID: uuid, Content: name, Properties: props, Children: children}
}

func TestLoadRejectsDuplicateUUIDsAcrossSources(t *testing.T) {
	primary := &loadTestClient{
		pages: []*graph.Page{{Name: "2026-01-01"}, {Name: "Time Maps"}},
		trees: map[string][]*graph.Block{
			"Time Maps":  {loadTestMap("map-deep", "Deep Work", true, "Mon-Fri 09:00-12:00")},
			"2026-01-01": {loadTestTask("dup-task", "TODO", "Primary task", "30m")},
		},
	}
	secondary := &loadTestClient{
		pages: []*graph.Page{{Name: "Inbox"}},
		trees: map[string][]*graph.Block{
			"Inbox": {loadTestTask("dup-task", "TODO", "Family task", "30m")},
		},
	}
	_, err := Load(t.Context(), loadTestConfig("Time Maps"), []run.Source{
		{Name: "work", Order: 0, Client: primary},
		{Name: "family", Order: 1, Client: secondary},
	})
	if err == nil {
		t.Fatal("Load accepted duplicate task UUID across sources")
	}
	if !strings.Contains(err.Error(), "dup-task") || !strings.Contains(err.Error(), "block UUIDs must be unique") {
		t.Fatalf("Load err = %v, want duplicate UUID diagnostic", err)
	}
}

func TestLoadRejectsDuplicateUUIDsWithinOneSource(t *testing.T) {
	client := &loadTestClient{
		pages: []*graph.Page{{Name: "2026-01-01"}, {Name: "Time Maps"}},
		trees: map[string][]*graph.Block{
			"Time Maps": {loadTestMap("map-deep", "Deep Work", true, "Mon-Fri 09:00-12:00")},
			"2026-01-01": {
				loadTestTask("dup-task", "TODO", "First copy", "30m"),
				loadTestTask("dup-task", "TODO", "Second copy", "30m"),
			},
		},
	}
	_, err := Load(t.Context(), loadTestConfig("Time Maps"), []run.Source{{Name: "work", Client: client}})
	if err == nil {
		t.Fatal("Load accepted duplicate task UUID in one source")
	}
	if !strings.Contains(err.Error(), "dup-task") || !strings.Contains(err.Error(), "appears more than once") {
		t.Fatalf("Load err = %v, want duplicate UUID diagnostic", err)
	}
}

func TestLoadUsesPrimaryTimeMapsAcrossSources(t *testing.T) {
	work := &loadTestClient{
		pages: []*graph.Page{{Name: "2026-01-01"}, {Name: "Time Maps"}},
		trees: map[string][]*graph.Block{
			"Time Maps": {loadTestMap("map-deep", "Deep Work", true, "Mon-Fri 09:00-12:00")},
			"2026-01-01": {
				loadTestTask("work-task", "TODO", "Work task", "30m", "time-map:: deep-work"),
			},
		},
	}
	family := &loadTestClient{
		pages: []*graph.Page{{Name: "Work"}, {Name: "Time Maps"}},
		trees: map[string][]*graph.Block{
			"Time Maps": {loadTestMap("map-local", "Local Only", false, "Sat 10:00-12:00")},
			"Work": {
				loadTestTask("family-canonical", "TODO", "Canonical map task", "45m", "time-map:: deep-work"),
				loadTestTask("family-local", "TODO", "Local map task", "15m", "time-map:: local-only"),
			},
		},
	}
	data, err := Load(t.Context(), loadTestConfig("Time Maps"), []run.Source{
		{Name: "work", Order: 0, Client: work, DefaultTimeMap: "deep-work"},
		{Name: "family", Order: 1, Client: family},
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(data.Tasks) != 3 {
		t.Fatalf("Tasks = %+v, want 3 merged", data.Tasks)
	}
	if data.GraphOf["work-task"] != "work" || data.GraphOf["family-canonical"] != "family" || data.GraphOf["family-local"] != "family" {
		t.Fatalf("GraphOf = %+v, want source graphs", data.GraphOf)
	}
	if data.PageOf["work-task"] != "2026-01-01" || data.PageOf["family-canonical"] != "Work" {
		t.Fatalf("PageOf = %+v, want source pages", data.PageOf)
	}
	if _, ok := data.Blocks["work-task"]; !ok {
		t.Fatal("work task block missing")
	}
	if _, ok := data.Blocks["family-canonical"]; !ok {
		t.Fatal("family task block missing")
	}
	if len(data.Inputs) != 2 || data.Inputs["work"].Graph != "work" || data.Inputs["family"].Graph != "family" {
		t.Fatalf("Inputs = %+v, want both source inputs", data.Inputs)
	}
	if len(data.TimeMaps) != 1 || data.TimeMaps[0].Slug != "deep-work" || !data.TimeMaps[0].Default {
		t.Fatalf("TimeMaps = %+v, want primary deep-work only", data.TimeMaps)
	}
	if len(data.Issues) != 1 {
		t.Fatalf("Issues = %+v, want only the canonical unknown-time-map issue", data.Issues)
	}
	issue := data.Issues[0]
	if issue.Kind != resolve.IssueUnknownTimeMap || !strings.Contains(issue.Detail, "local-only") {
		t.Fatalf("issue = %+v, want unknown-time-map for local-only", issue)
	}
	for _, is := range data.Issues {
		if is.Kind == resolve.IssueDefaultMapCount || is.Kind == resolve.IssueMissingTimeMapsPage {
			t.Fatalf("secondary Time Maps issue leaked: %+v", is)
		}
	}
	if data.Location == nil || data.Location.String() != "UTC" {
		t.Fatalf("Location = %v, want UTC", data.Location)
	}
	if data.TimeMapsPage != "Time Maps" || data.NewTaskTemplate != "TODO \nduration:: 25m\n" {
		t.Fatalf("Load config fields = page %q template %q", data.TimeMapsPage, data.NewTaskTemplate)
	}
	if len(data.Sources) != 2 || data.Sources[0].Name != "work" || data.Sources[1].Name != "family" {
		t.Fatalf("Sources = %+v, want both preserved", data.Sources)
	}
}

func TestLoadReportsMissingTimeMapsPage(t *testing.T) {
	client := &loadTestClient{
		pages: []*graph.Page{{Name: "2026-01-01"}},
		trees: map[string][]*graph.Block{
			"2026-01-01": {loadTestTask("task-1", "TODO", "Unscheduled map task", "30m")},
		},
	}
	data, err := Load(t.Context(), loadTestConfig("Work Maps"), []run.Source{{Name: "", Client: client}})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(data.Tasks) != 1 || data.Tasks[0].ID != "task-1" {
		t.Fatalf("Tasks = %+v, want task-1", data.Tasks)
	}
	if data.TimeMapsPage != "Work Maps" {
		t.Fatalf("TimeMapsPage = %q, want configured page", data.TimeMapsPage)
	}
	found := false
	for _, is := range data.Issues {
		if is.Kind == resolve.IssueMissingTimeMapsPage && strings.Contains(is.Context, "Work Maps") {
			found = true
		}
	}
	if !found {
		t.Fatalf("Issues = %+v, want missing-time-maps-page for configured page", data.Issues)
	}
}

func TestLoadReturnsSourceLoadFailure(t *testing.T) {
	boom := errors.New("backend offline")
	tests := []struct {
		name    string
		sources []run.Source
		want    []string
	}{
		{
			name:    "single unnamed source",
			sources: []run.Source{{Client: &loadTestClient{pagesErr: boom}}},
			want:    []string{"backend offline"},
		},
		{
			name:    "named source is labelled",
			sources: []run.Source{{Name: "work", Client: &loadTestClient{pagesErr: boom}}},
			want:    []string{"graph work:", "backend offline"},
		},
		{
			name: "later source tree failure",
			sources: []run.Source{
				{
					Name: "work",
					Client: &loadTestClient{
						pages: []*graph.Page{{Name: "2026-01-01"}, {Name: "Time Maps"}},
						trees: map[string][]*graph.Block{
							"Time Maps":  {loadTestMap("map-deep", "Deep Work", true, "Mon-Fri 09:00-12:00")},
							"2026-01-01": {loadTestTask("work-task", "TODO", "Work task", "30m")},
						},
					},
				},
				{
					Name: "family",
					Client: &loadTestClient{
						pages:   []*graph.Page{{Name: "Inbox"}},
						treeErr: errors.New("tree exploded"),
					},
				},
			},
			want: []string{"graph family:", "tree exploded"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := Load(t.Context(), loadTestConfig("Time Maps"), tt.sources)
			if err == nil {
				t.Fatal("Load succeeded, want failure")
			}
			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("Load err = %v, want %q", err, want)
				}
			}
			if len(data.Tasks) != 0 || len(data.Sources) != 0 || data.Location != nil {
				t.Fatalf("Load returned partial data on failure: %+v", data)
			}
		})
	}
}

func TestLoadRejectsInvalidTimezone(t *testing.T) {
	cfg := loadTestConfig("Time Maps")
	cfg.Scheduling.Timezone = "Mars/Olympus_Mons"
	_, err := Load(t.Context(), cfg, []run.Source{{Client: &loadTestClient{}}})
	if err == nil {
		t.Fatal("Load accepted invalid timezone")
	}
	if !strings.Contains(err.Error(), "scheduling.timezone") {
		t.Fatalf("Load err = %v, want timezone diagnostic", err)
	}
}
