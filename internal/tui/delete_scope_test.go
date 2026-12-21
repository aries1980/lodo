package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/keep"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/parse"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
)

const (
	deleteTargetID     = "11111111-1111-4111-8111-111111111111"
	deleteChildTaskID  = "22222222-2222-4222-8222-222222222222"
	deleteChildTask2ID = "33333333-3333-4333-8333-333333333333"
	deleteChildNoteID  = "44444444-4444-4444-8444-444444444444"
	deleteGrandNoteID  = "55555555-5555-4555-8555-555555555555"
	deleteDependentID  = "66666666-6666-4666-8666-666666666666"
	deleteGhostID      = "77777777-7777-4777-8777-777777777777"
	deleteGhostTaskID  = "88888888-8888-4888-8888-888888888888"
	deleteNewChildID   = "99999999-9999-4999-8999-999999999999"
)

func deleteScopeData(sourceName, backend string, client graph.Client, page string, tree []*graph.Block, tasks []model.Task) Data {
	data := testData()
	data.Tasks = tasks
	data.Sources = []run.Source{{Name: sourceName, Backend: backend, Client: client}}
	pages := []*graph.Page{{Name: page, UUID: page + "-page"}, {Name: "Time Maps", UUID: "tm-page"}}
	trees := map[string][]*graph.Block{
		"Time Maps": {{
			UUID: "map-1", Content: "Deep Work", Properties: map[string]any{"default": true},
			Children: []*graph.Block{{UUID: "w-1", Content: "Mon-Fri 09:00-12:00"}},
		}},
		page: tree,
	}
	for _, blocks := range trees {
		_ = graph.Walk(blocks, func(b *graph.Block) error {
			if b.PropsText == nil {
				if props := parse.PropsFromContent(b.Content); len(props) > 0 {
					b.PropsText = props
				}
			}
			if b.Marker == "" {
				b.Marker = parse.MarkerFromContent(b.Content)
			}
			return nil
		})
	}
	data.Blocks = map[string]*graph.Block{}
	data.PageOf = map[string]string{}
	data.GraphOf = map[string]string{}
	for name, blocks := range trees {
		_ = graph.Walk(blocks, func(b *graph.Block) error {
			if b.UUID == "" {
				return nil
			}
			data.Blocks[b.UUID] = deepCopyBlock(b)
			data.PageOf[b.UUID] = name
			data.GraphOf[b.UUID] = sourceName
			return nil
		})
	}
	data.Inputs = map[string]resolve.Input{
		sourceName: {
			Graph:        sourceName,
			Pages:        pages,
			Trees:        deepCopyTrees(trees),
			TimeMapsPage: "Time Maps",
			Location:     time.UTC,
		},
	}
	return data
}

func deleteScopeTree() []*graph.Block {
	return []*graph.Block{{
		UUID: deleteTargetID, Content: "TODO Release project\nduration:: 30m", Marker: "TODO",
		Children: []*graph.Block{
			{UUID: deleteChildTaskID, Content: "TODO Ship backend\nduration:: 20m", Marker: "TODO"},
			{UUID: deleteChildTask2ID, Content: "DOING QA pass\nduration:: 15m", Marker: "DOING"},
			{UUID: deleteChildNoteID, Content: "Checklist note", Children: []*graph.Block{
				{UUID: deleteGrandNoteID, Content: "Nested note"},
			}},
		},
	}}
}

func TestDeleteConfirmationShowsFullScope(t *testing.T) {
	deletes := 0
	client := &modelTestClient{delete: func(context.Context, string) error {
		deletes++
		return nil
	}}
	data := deleteScopeData("work", "logseq", client, "Projects", deleteScopeTree(), []model.Task{
		{ID: deleteTargetID, Text: "Release project", Container: true},
	})
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('d'))
	confirm := next.(Model)
	if confirm.state != stateDeleteConfirm {
		t.Fatalf("state = %v, want delete confirmation", confirm.state)
	}
	view := confirm.View().Content
	for _, want := range []string{
		"Delete task — confirmation", "Release project", "Source: work", "Page: Projects",
		"2 tasks, 2 notes", "Ship backend", "QA pass", "Checklist note", "Nested note",
		"y: delete", "esc/n: cancel",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("delete confirmation missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(strings.ToLower(view), "broken reference") {
		t.Fatalf("delete confirmation invented broken references:\n%s", view)
	}
	next, _ = confirm.Update(runeKey('n'))
	if next.(Model).state != stateList || deletes != 0 {
		t.Fatalf("cancel delete: state=%v deletes=%d", next.(Model).state, deletes)
	}
}

func TestDeleteConfirmationShowsProvenBrokenReferencesOnly(t *testing.T) {
	tree := append(deleteScopeTree(), []*graph.Block{
		{
			UUID: deleteDependentID, Content: "TODO Dependent work\nduration:: 15m\ndepends:: ((" + deleteTargetID + "))",
			Marker: "TODO",
		},
		{
			UUID: deleteGhostTaskID, Content: "TODO Unrelated ghost\nduration:: 15m\ndepends:: ((" + deleteGhostID + "))",
			Marker: "TODO",
		},
	}...)
	client := &modelTestClient{}
	data := deleteScopeData("work", "logseq", client, "Projects", tree, []model.Task{
		{ID: deleteTargetID, Text: "Release project", Container: true},
		{ID: deleteDependentID, Text: "Dependent work"},
		{ID: deleteGhostTaskID, Text: "Unrelated ghost"},
	})
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('d'))
	view := next.(Model).View().Content
	for _, want := range []string{
		"Broken references after delete", "Dependent work", "depends:: ((" + deleteTargetID + "))",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("delete confirmation missing proven broken reference %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "Unrelated ghost") || strings.Contains(view, deleteGhostID) {
		t.Fatalf("delete confirmation included pre-existing unrelated issue:\n%s", view)
	}
}

func TestDeleteConfirmationOmitsBrokenReferencesWhenResolverFindsNone(t *testing.T) {
	tree := []*graph.Block{{
		UUID: deleteTargetID, Content: "TODO Release project\nduration:: 30m", Marker: "TODO",
	}}
	data := deleteScopeData("work", "logseq", &modelTestClient{}, "Projects", tree, []model.Task{
		{ID: deleteTargetID, Text: "Release project"},
	})
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('d'))
	view := next.(Model).View().Content
	if strings.Contains(strings.ToLower(view), "broken reference") {
		t.Fatalf("delete confirmation showed unproven broken references:\n%s", view)
	}
}

func TestDeleteAbortsWhenSubtreeChangesBetweenPromptAndConfirm(t *testing.T) {
	cases := []struct {
		name   string
		mutate func([]*graph.Block)
		want   string
	}{
		{
			name: "new child added",
			mutate: func(tree []*graph.Block) {
				tree[0].Children = append(tree[0].Children, &graph.Block{
					UUID: deleteNewChildID, Content: "TODO New child\nduration:: 10m", Marker: "TODO",
				})
			},
			want: "New child",
		},
		{
			name: "child content changed",
			mutate: func(tree []*graph.Block) {
				tree[0].Children[0].Content = "TODO Ship backend revised\nduration:: 40m"
			},
			want: "Ship backend revised",
		},
		{
			name: "child removed",
			mutate: func(tree []*graph.Block) {
				tree[0].Children = tree[0].Children[:1]
			},
			want: "Affected descendants: 1 task, 0 notes",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			live := deepCopyTrees(map[string][]*graph.Block{"Projects": deleteScopeTree()})["Projects"]
			deletes := 0
			client := &modelTestClient{
				tree: func(context.Context, string, string) ([]*graph.Block, error) {
					return deepCopyTrees(map[string][]*graph.Block{"Projects": live})["Projects"], nil
				},
				delete: func(context.Context, string) error {
					deletes++
					return nil
				},
			}
			data := deleteScopeData("work", "logseq", client, "Projects", deleteScopeTree(), []model.Task{
				{ID: deleteTargetID, Text: "Release project", Container: true},
			})
			m := modelForTest(context.Background(), data, nil)
			next, _ := m.Update(runeKey('d'))
			confirm := next.(Model)
			tt.mutate(live)
			next, cmd := confirm.Update(runeKey('y'))
			if cmd == nil {
				t.Fatal("confirm delete returned no command")
			}
			msg := cmd()
			if _, ok := msg.(actionStaleMsg); !ok {
				t.Fatalf("changed subtree result = %T (%+v), want actionStaleMsg", msg, msg)
			}
			next, _ = next.(Model).Update(msg)
			conflict := next.(Model)
			if conflict.state != stateConflict || conflict.conflictAction != actionDelete || deletes != 0 {
				t.Fatalf("changed subtree: state=%v action=%v deletes=%d", conflict.state, conflict.conflictAction, deletes)
			}
			view := conflict.View().Content
			for _, want := range []string{"delete blocked", "Affected subtree changed", tt.want} {
				if !strings.Contains(view, want) {
					t.Fatalf("changed subtree conflict missing %q:\n%s", want, view)
				}
			}
		})
	}
}

func TestDeleteUnchangedTreeConfirmsAndDeletes(t *testing.T) {
	live := deleteScopeTree()
	deletedIDs := []string{}
	client := &modelTestClient{
		tree: func(context.Context, string, string) ([]*graph.Block, error) {
			return deepCopyTrees(map[string][]*graph.Block{"Projects": live})["Projects"], nil
		},
		delete: func(_ context.Context, id string) error {
			deletedIDs = append(deletedIDs, id)
			return nil
		},
	}
	data := deleteScopeData("work", "logseq", client, "Projects", deleteScopeTree(), []model.Task{
		{ID: deleteTargetID, Text: "Release project", Container: true},
	})
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('d'))
	confirm := next.(Model)
	_, cmd := confirm.Update(runeKey('y'))
	if cmd == nil {
		t.Fatal("delete confirm returned no command")
	}
	msg, ok := cmd().(taskActionMsg)
	if !ok || msg.err != nil || msg.action != actionDelete {
		t.Fatalf("delete result = %#v", msg)
	}
	if len(deletedIDs) != 1 || deletedIDs[0] != deleteTargetID {
		t.Fatalf("deleted IDs = %v", deletedIDs)
	}
}

func TestDeleteOverrideRechecksReviewedSubtree(t *testing.T) {
	live := deleteScopeTree()
	deletes := 0
	client := &modelTestClient{
		tree: func(context.Context, string, string) ([]*graph.Block, error) {
			return deepCopyTrees(map[string][]*graph.Block{"Projects": live})["Projects"], nil
		},
		delete: func(context.Context, string) error {
			deletes++
			return nil
		},
	}
	data := deleteScopeData("work", "logseq", client, "Projects", deleteScopeTree(), []model.Task{
		{ID: deleteTargetID, Text: "Release project", Container: true},
	})
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('d'))
	confirm := next.(Model)
	live[0].Children = append(live[0].Children, &graph.Block{
		UUID: deleteNewChildID, Content: "TODO New child\nduration:: 10m", Marker: "TODO",
	})
	_, cmd := confirm.Update(runeKey('y'))
	next, _ = next.(Model).Update(cmd())
	conflict := next.(Model)
	live[0].Children[0].Content = "TODO Child changed again\nduration:: 45m"
	next, recheck := conflict.Update(runeKey('o'))
	if recheck == nil {
		t.Fatal("delete anyway returned no recheck command")
	}
	msg := recheck()
	if _, ok := msg.(actionStaleMsg); !ok {
		t.Fatalf("delete override recheck = %T, want actionStaleMsg", msg)
	}
	next, _ = next.(Model).Update(msg)
	refreshed := next.(Model)
	if refreshed.state != stateConflict || deletes != 0 {
		t.Fatalf("refreshed conflict: state=%v deletes=%d", refreshed.state, deletes)
	}
	if view := refreshed.View().Content; !strings.Contains(view, "Child changed again") {
		t.Fatalf("refreshed delete conflict missing latest child:\n%s", view)
	}
	_, writeCmd := refreshed.Update(runeKey('o'))
	if writeCmd == nil {
		t.Fatal("second delete anyway returned no command")
	}
	if msg, ok := writeCmd().(taskActionMsg); !ok || msg.err != nil {
		t.Fatalf("second delete anyway result = %#v", writeCmd())
	}
	if deletes != 1 {
		t.Fatalf("deletes = %d, want 1", deletes)
	}
}

func TestDeleteUnknownImpactIsExplicitForKeepPersonal(t *testing.T) {
	// Keep Personal flattens list items on read but deletes nested children,
	// so a client without adapter scope must warn instead of implying zero.
	flat := []*graph.Block{{
		UUID: deleteTargetID, Content: "TODO Parent task\nduration:: 30m", Marker: "TODO",
	}}
	deletes := 0
	client := &modelTestClient{
		tree: func(context.Context, string, string) ([]*graph.Block, error) {
			return deepCopyTrees(map[string][]*graph.Block{"Projects": flat})["Projects"], nil
		},
		delete: func(context.Context, string) error {
			deletes++
			return nil
		},
	}
	data := deleteScopeData("keep", keep.BackendPersonal, client, "Projects", flat, []model.Task{
		{ID: deleteTargetID, Text: "Parent task"},
	})
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('d'))
	confirm := next.(Model)
	view := confirm.View().Content
	for _, want := range []string{"Affected descendants: unknown", "nested"} {
		if !strings.Contains(view, want) {
			t.Fatalf("unknown impact confirmation missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "Affected descendants: 0") {
		t.Fatalf("unknown impact confirmation implied zero:\n%s", view)
	}
	_, cmd := confirm.Update(runeKey('y'))
	if cmd == nil {
		t.Fatal("confirm unknown-impact delete returned no command")
	}
	msg, ok := cmd().(taskActionMsg)
	if !ok || msg.err != nil || deletes != 1 {
		t.Fatalf("unknown-impact delete result = %#v deletes=%d", msg, deletes)
	}
}

type descendantReporterClient struct {
	*modelTestClient
	descendants []*graph.Block
	ok          bool
}

func (c *descendantReporterClient) DeleteDescendants(string) ([]*graph.Block, bool) {
	out := make([]*graph.Block, 0, len(c.descendants))
	for _, b := range c.descendants {
		out = append(out, deepCopyBlock(b))
	}
	return out, c.ok
}

func TestDeleteUsesAdapterDescendantInformation(t *testing.T) {
	base := &modelTestClient{tree: func(context.Context, string, string) ([]*graph.Block, error) {
		return []*graph.Block{{
			UUID: deleteTargetID, Content: "TODO Parent task\nduration:: 30m", Marker: "TODO",
		}}, nil
	}}
	client := &descendantReporterClient{
		modelTestClient: base,
		descendants: []*graph.Block{
			{UUID: deleteChildTaskID, Content: "TODO Hidden child\nduration:: 15m", Marker: "TODO"},
			{UUID: deleteChildNoteID, Content: "Hidden note"},
		},
		ok: true,
	}
	tree := []*graph.Block{{
		UUID: deleteTargetID, Content: "TODO Parent task\nduration:: 30m", Marker: "TODO",
	}}
	data := deleteScopeData("keep", keep.BackendPersonal, client, "Projects", tree, []model.Task{
		{ID: deleteTargetID, Text: "Parent task"},
	})
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('d'))
	view := next.(Model).View().Content
	for _, want := range []string{"1 task, 1 note", "Hidden child", "Hidden note"} {
		if !strings.Contains(view, want) {
			t.Fatalf("adapter descendant confirmation missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(strings.ToLower(view), "unknown") {
		t.Fatalf("adapter-provided scope should not warn unknown:\n%s", view)
	}

	client.ok = false
	next, _ = m.Update(runeKey('d'))
	view = next.(Model).View().Content
	if !strings.Contains(view, "Affected descendants: unknown") {
		t.Fatalf("failed adapter reporter did not warn unknown impact:\n%s", view)
	}
}

func TestDeleteHelpMentionsScopeAndUnknownImpact(t *testing.T) {
	flat := []*graph.Block{{
		UUID: deleteTargetID, Content: "TODO Parent task\nduration:: 30m", Marker: "TODO",
	}}
	data := deleteScopeData("keep", keep.BackendPersonal, &modelTestClient{}, "Projects", flat, []model.Task{
		{ID: deleteTargetID, Text: "Parent task"},
	})
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(runeKey('d'))
	next, _ = next.(Model).Update(runeKey('?'))
	help := next.(Model).View().Content
	if !strings.Contains(help, "Help — Delete task") || !strings.Contains(help, "unknown") {
		t.Fatalf("delete help missing unknown-impact warning:\n%s", help)
	}
}
