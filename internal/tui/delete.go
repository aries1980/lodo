package tui

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/keep"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
	"github.com/aries1980/lodo/internal/termtext"
)

type deleteDescendant struct {
	ID     string
	Title  string
	IsTask bool
	Depth  int
}

type subtreeEntry struct {
	ID         string
	ParentID   string
	Content    string
	Marker     string
	Depth      int
	Properties map[string]any
}

type deleteSnapshot struct {
	Entries []subtreeEntry
}

type deleteScope struct {
	ID              string
	Source          string
	SourceName      string
	Page            string
	Title           string
	Descendants     []deleteDescendant
	TaskCount       int
	NoteCount       int
	UnknownImpact   bool
	UnknownReason   string
	BrokenRefs      []resolve.Issue
	Snapshot        []subtreeEntry
	AdapterSnapshot bool
}

type deleteLiveState struct {
	version       blockVersion
	found         bool
	visible       []*graph.Block
	adapterBlocks []*graph.Block
	adapterUsed   bool
	adapterOK     bool
	source        run.Source
	sourceFound   bool
}

func loadedSubtreeChildren(data Data, id string) []*graph.Block {
	if input, ok := data.Inputs[data.GraphOf[id]]; ok {
		if target := findBlock(input.Trees, id); target != nil {
			return target.Children
		}
	}
	if block := data.Blocks[id]; block != nil {
		return block.Children
	}
	return nil
}

func adapterDeleteDescendants(source run.Source, sourceFound bool, id string) ([]*graph.Block, bool, bool) {
	if !sourceFound || source.Client == nil {
		return nil, false, false
	}
	reporter, ok := source.Client.(graph.DeleteDescendantReporter)
	if !ok {
		return nil, false, false
	}
	blocks, known := reporter.DeleteDescendants(id)
	return blocks, known, true
}

func deleteImpactUnknown(source run.Source, sourceFound, adapterUsed, adapterOK bool) (bool, string) {
	if adapterUsed {
		if adapterOK {
			return false, ""
		}
		return true, "the adapter could not report descendants not shown in the loaded block tree"
	}
	if !sourceFound || source.Client == nil {
		return true, "the source adapter is unavailable, so its deletion scope cannot be verified"
	}
	if strings.TrimSpace(source.Backend) == keep.BackendPersonal {
		return true, "this Keep source may delete nested checklist items not shown in the loaded block tree"
	}
	return false, ""
}

func subtreeSnapshotEntries(targetID string, blocks []*graph.Block) []subtreeEntry {
	var out []subtreeEntry
	seen := map[*graph.Block]bool{}
	var walk func([]*graph.Block, string, int)
	walk = func(list []*graph.Block, parentID string, depth int) {
		for _, block := range list {
			if block == nil || seen[block] {
				continue
			}
			seen[block] = true
			out = append(out, subtreeEntry{
				ID:         block.UUID,
				ParentID:   parentID,
				Content:    block.Content,
				Marker:     canonicalMarker(block),
				Depth:      depth,
				Properties: canonicalProperties(block),
			})
			walk(block.Children, block.UUID, depth+1)
		}
	}
	walk(blocks, targetID, 1)
	return out
}

func isTaskMarker(marker string) bool {
	switch strings.ToUpper(strings.TrimSpace(marker)) {
	case string(model.MarkerTODO), string(model.MarkerDOING),
		string(model.MarkerDONE), string(model.MarkerCANCELLED):
		return true
	}
	return false
}

func deleteDescendantsFromEntries(entries []subtreeEntry) []deleteDescendant {
	out := make([]deleteDescendant, 0, len(entries))
	for _, entry := range entries {
		title := taskTitleFromContent(entry.Content)
		if strings.TrimSpace(title) == "" {
			title = entry.ID
		}
		if strings.TrimSpace(title) == "" {
			title = "untitled"
		}
		out = append(out, deleteDescendant{
			ID:     entry.ID,
			Title:  title,
			IsTask: isTaskMarker(entry.Marker),
			Depth:  entry.Depth,
		})
	}
	return out
}

func deleteSnapshotEqual(a, b deleteSnapshot) bool {
	if len(a.Entries) != len(b.Entries) {
		return false
	}
	for i := range a.Entries {
		left, right := a.Entries[i], b.Entries[i]
		if left.ID != right.ID || left.ParentID != right.ParentID ||
			left.Content != right.Content || left.Marker != right.Marker ||
			left.Depth != right.Depth || !reflect.DeepEqual(left.Properties, right.Properties) {
			return false
		}
	}
	return true
}

func deleteSourceLabel(sourceName string, source run.Source, sourceFound bool) string {
	if sourceFound {
		return sourceLabel(source)
	}
	if strings.TrimSpace(sourceName) != "" {
		return sourceName
	}
	return "default"
}

func makeDeleteScope(data Data, id, title string, source run.Source, sourceFound bool, visible, adapterBlocks []*graph.Block, adapterUsed, adapterOK bool) deleteScope {
	adapterSnapshot := adapterUsed && adapterOK
	blocks := visible
	if adapterSnapshot {
		blocks = adapterBlocks
	}
	entries := subtreeSnapshotEntries(id, blocks)
	descendants := deleteDescendantsFromEntries(entries)
	taskCount, noteCount := 0, 0
	for _, descendant := range descendants {
		if descendant.IsTask {
			taskCount++
		} else {
			noteCount++
		}
	}
	unknown, reason := deleteImpactUnknown(source, sourceFound, adapterUsed, adapterOK)
	sourceName := data.GraphOf[id]
	return deleteScope{
		ID:              id,
		Source:          deleteSourceLabel(sourceName, source, sourceFound),
		SourceName:      sourceName,
		Page:            data.PageOf[id],
		Title:           title,
		Descendants:     descendants,
		TaskCount:       taskCount,
		NoteCount:       noteCount,
		UnknownImpact:   unknown,
		UnknownReason:   reason,
		BrokenRefs:      predictBrokenReferences(data, sourceName, id),
		Snapshot:        entries,
		AdapterSnapshot: adapterSnapshot,
	}
}

func (m Model) deleteScopeForTask(id, title string) deleteScope {
	source, sourceFound := findSource(m.data, m.data.GraphOf[id])
	visible := loadedSubtreeChildren(m.data, id)
	adapterBlocks, adapterOK, adapterUsed := adapterDeleteDescendants(source, sourceFound, id)
	return makeDeleteScope(m.data, id, title, source, sourceFound, visible, adapterBlocks, adapterUsed, adapterOK)
}

func removeBlockFromTrees(trees map[string][]*graph.Block, id string) (map[string][]*graph.Block, bool) {
	copied := deepCopyTrees(trees)
	removed := false
	var filter func([]*graph.Block) []*graph.Block
	filter = func(blocks []*graph.Block) []*graph.Block {
		out := make([]*graph.Block, 0, len(blocks))
		for _, block := range blocks {
			if block == nil {
				continue
			}
			if block.UUID == id {
				removed = true
				continue
			}
			block.Children = filter(block.Children)
			out = append(out, block)
		}
		return out
	}
	for page, tree := range copied {
		copied[page] = filter(tree)
	}
	return copied, removed
}

func issueComparisonKey(issue resolve.Issue) string {
	return issue.Kind + "\x00" + issue.Context + "\x00" + issue.Detail
}

func predictBrokenReferences(data Data, sourceName, targetID string) []resolve.Issue {
	input, ok := data.Inputs[sourceName]
	if !ok {
		return nil
	}
	if input.Location == nil {
		if data.Location != nil {
			input.Location = data.Location
		} else {
			input.Location = time.UTC
		}
	}
	before, err := resolve.Resolve(input)
	if err != nil {
		return nil
	}
	beforeIssues := make(map[string]bool, len(before.Issues))
	for _, issue := range before.Issues {
		beforeIssues[issueComparisonKey(issue)] = true
	}
	trees, removed := removeBlockFromTrees(input.Trees, targetID)
	if !removed {
		return nil
	}
	afterInput := input
	afterInput.Trees = trees
	after, err := resolve.Resolve(afterInput)
	if err != nil {
		return nil
	}
	var added []resolve.Issue
	seen := map[string]bool{}
	for _, issue := range after.Issues {
		if issue.Kind != resolve.IssueUnknownDependency {
			continue
		}
		key := issueComparisonKey(issue)
		if beforeIssues[key] || seen[key] {
			continue
		}
		seen[key] = true
		added = append(added, issue)
	}
	slices.SortFunc(added, func(a, b resolve.Issue) int {
		if cmp := strings.Compare(a.Context, b.Context); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.Detail, b.Detail)
	})
	return added
}

func brokenReferenceLines(data Data, issue resolve.Issue) []string {
	detail := "    [" + termtext.Line(issue.Kind) + "] " + termtext.Line(issue.Detail)
	for _, task := range data.Tasks {
		if task.ID != "" && containsBlockID(issue.Context, task.ID) {
			return []string{
				fmt.Sprintf("  - %q (%s)", task.Text, termtext.Line(task.ID)),
				detail,
			}
		}
	}
	return []string{"  - " + termtext.Line(issue.Context), detail}
}

func countLabel(count int, singular, plural string) string {
	if count == 1 {
		return fmt.Sprintf("%d %s", count, singular)
	}
	return fmt.Sprintf("%d %s", count, plural)
}

func deleteDescendantLines(descendants []deleteDescendant) []string {
	shown := descendants
	if len(shown) > 5 {
		shown = shown[:5]
	}
	lines := make([]string, 0, len(shown)+1)
	for _, descendant := range shown {
		kind := "note"
		if descendant.IsTask {
			kind = "task"
		}
		indent := ""
		if descendant.Depth > 1 {
			indent = strings.Repeat("  ", descendant.Depth-1)
		}
		title := termtext.Line(descendant.Title)
		if title == "" {
			title = termtext.Line(descendant.ID)
		}
		if title == "" {
			title = "untitled"
		}
		lines = append(lines, fmt.Sprintf("  - %s[%s] %s", indent, kind, title))
	}
	if remaining := len(descendants) - len(shown); remaining > 0 {
		lines = append(lines, fmt.Sprintf("  +%d more", remaining))
	}
	return lines
}

func (m Model) deleteScopeLines(scope deleteScope) []string {
	lines := make([]string, 0, 8)
	if scope.UnknownImpact {
		reason := scope.UnknownReason
		if reason == "" {
			reason = "the source may delete descendants not shown in the loaded graph"
		}
		lines = append(lines, "Affected descendants: unknown — "+reason+".")
		if len(scope.Descendants) > 0 {
			lines = append(lines, fmt.Sprintf("Visible descendants: %s, %s:",
				countLabel(scope.TaskCount, "task", "tasks"),
				countLabel(scope.NoteCount, "note", "notes")))
			lines = append(lines, deleteDescendantLines(scope.Descendants)...)
		}
	} else {
		lines = append(lines, fmt.Sprintf("Affected descendants: %s, %s.",
			countLabel(scope.TaskCount, "task", "tasks"),
			countLabel(scope.NoteCount, "note", "notes")))
		lines = append(lines, deleteDescendantLines(scope.Descendants)...)
	}
	if len(scope.BrokenRefs) > 0 {
		lines = append(lines, "Broken references after delete (proven by resolver comparison):")
		for _, issue := range scope.BrokenRefs {
			lines = append(lines, brokenReferenceLines(m.data, issue)...)
		}
	}
	for i, line := range lines {
		lines[i] = termtext.Line(line)
	}
	return lines
}

func fetchDeleteLiveState(ctx context.Context, data Data, id string) (deleteLiveState, error) {
	source, sourceFound := findSource(data, data.GraphOf[id])
	version, block, found, err := fetchBlockVersionAndBlock(ctx, data, id)
	if err != nil {
		return deleteLiveState{}, err
	}
	state := deleteLiveState{
		version: version, found: found,
		source: source, sourceFound: sourceFound,
	}
	if found && block != nil {
		state.visible = block.Children
	}
	if found && sourceFound && source.Client != nil {
		if reporter, ok := source.Client.(graph.DeleteDescendantReporter); ok {
			state.adapterUsed = true
			state.adapterBlocks, state.adapterOK = reporter.DeleteDescendants(id)
		}
	}
	return state, nil
}

func (m Model) fetchDeleteLiveState(ctx context.Context, data Data, id string) (deleteLiveState, error) {
	if m.ops.fetchBlock != nil || m.ops.fetchVersion != nil {
		current, found, err := m.fetchCurrentVersion(ctx, data, id)
		if err != nil {
			return deleteLiveState{}, err
		}
		source, sourceFound := findSource(data, data.GraphOf[id])
		state := deleteLiveState{
			version: current, found: found,
			visible: loadedSubtreeChildren(data, id),
			source:  source, sourceFound: sourceFound,
		}
		if found && sourceFound && source.Client != nil {
			pageName := data.PageOf[id]
			pageUUID := pageUUIDFor(data, data.GraphOf[id], pageName)
			if tree, treeErr := source.Client.Tree(ctx, pageUUID, pageName); treeErr == nil && tree != nil {
				if block, _ := findBlockWithPath(tree, id); block != nil {
					state.visible = block.Children
				}
			}
			if reporter, ok := source.Client.(graph.DeleteDescendantReporter); ok {
				state.adapterUsed = true
				state.adapterBlocks, state.adapterOK = reporter.DeleteDescendants(id)
			}
		}
		return state, nil
	}
	return fetchDeleteLiveState(ctx, data, id)
}

func scopeFromLiveState(data Data, id, title string, state deleteLiveState) deleteScope {
	if !state.found {
		return deleteScope{
			ID: id, SourceName: data.GraphOf[id], Page: data.PageOf[id], Title: title,
		}
	}
	return makeDeleteScope(data, id, title, state.source, state.sourceFound,
		state.visible, state.adapterBlocks, state.adapterUsed, state.adapterOK)
}
