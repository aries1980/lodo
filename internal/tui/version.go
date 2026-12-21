package tui

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/parse"
)

type blockVersion struct {
	ID         string
	Graph      string
	Page       string
	PageUUID   string
	UUID       string
	ParentPath []string
	Content    string
	Marker     string
	Properties map[string]any
}

func canonicalMarker(b *graph.Block) string {
	if b == nil {
		return ""
	}
	if marker := strings.TrimSpace(b.Marker); marker != "" {
		return strings.ToUpper(marker)
	}
	return parse.MarkerFromContent(b.Content)
}

func canonicalProperties(b *graph.Block) map[string]any {
	if b == nil {
		return nil
	}
	merged := make(map[string]any, len(b.Properties)+len(b.PropsText))
	for k, v := range b.Properties {
		if key := canonicalPropKey(k); key != "" {
			merged[key] = v
		}
	}
	for k, v := range b.PropsText {
		if key := canonicalPropKey(k); key != "" {
			merged[key] = v
		}
	}
	if len(merged) == 0 {
		for k, v := range parse.PropsFromContent(b.Content) {
			if key := canonicalPropKey(k); key != "" {
				merged[key] = v
			}
		}
	}
	if len(merged) == 0 {
		return nil
	}
	return merged
}

func canonicalPropKey(key string) string {
	return strings.ToLower(parse.NormalizePropKey(key))
}

func blockVersionFromBlock(id, graphName, pageName, pageUUID string, parentPath []string, b *graph.Block) blockVersion {
	uuid := id
	if b != nil && b.UUID != "" {
		uuid = b.UUID
	}
	v := blockVersion{
		ID:         id,
		Graph:      graphName,
		Page:       pageName,
		PageUUID:   pageUUID,
		UUID:       uuid,
		ParentPath: append([]string(nil), parentPath...),
	}
	if b != nil {
		v.Content = b.Content
		v.Marker = canonicalMarker(b)
		v.Properties = canonicalProperties(b)
	}
	return v
}

func pageUUIDFor(data Data, graphName, pageName string) string {
	input, ok := data.Inputs[graphName]
	if !ok {
		return ""
	}
	for _, p := range input.Pages {
		if p != nil && p.Name == pageName {
			return p.UUID
		}
	}
	return ""
}

func findBlockWithPath(blocks []*graph.Block, uuid string) (*graph.Block, []string) {
	var found *graph.Block
	var path []string
	seen := make(map[*graph.Block]bool)
	var walk func([]*graph.Block, []string)
	walk = func(list []*graph.Block, parents []string) {
		for _, b := range list {
			if found != nil {
				return
			}
			if b == nil || seen[b] {
				continue
			}
			seen[b] = true
			if b.UUID == uuid {
				found = b
				path = append([]string(nil), parents...)
				return
			}
			walk(b.Children, append(append([]string(nil), parents...), b.UUID))
		}
	}
	walk(blocks, nil)
	return found, path
}

func loadedBlockVersion(data Data, id string) blockVersion {
	graphName := data.GraphOf[id]
	pageName := data.PageOf[id]
	pageUUID := pageUUIDFor(data, graphName, pageName)
	var parentPath []string
	if input, ok := data.Inputs[graphName]; ok {
		if tree := input.Trees[pageName]; tree != nil {
			if _, path := findBlockWithPath(tree, id); len(path) > 0 {
				parentPath = path
			}
		}
	}
	return blockVersionFromBlock(id, graphName, pageName, pageUUID, parentPath, data.Blocks[id])
}

func versionEqual(a, b blockVersion) bool {
	if a.ID != b.ID || a.Graph != b.Graph || a.Page != b.Page || a.PageUUID != b.PageUUID ||
		a.UUID != b.UUID || a.Content != b.Content || a.Marker != b.Marker {
		return false
	}
	if len(a.ParentPath) != len(b.ParentPath) {
		return false
	}
	for i := range a.ParentPath {
		if a.ParentPath[i] != b.ParentPath[i] {
			return false
		}
	}
	return reflect.DeepEqual(a.Properties, b.Properties)
}

func fetchBlockVersion(ctx context.Context, data Data, id string) (blockVersion, bool, error) {
	version, _, found, err := fetchBlockVersionAndBlock(ctx, data, id)
	return version, found, err
}

func fetchBlockVersionAndBlock(ctx context.Context, data Data, id string) (blockVersion, *graph.Block, bool, error) {
	graphName := data.GraphOf[id]
	source, found := findSource(data, graphName)
	if !found || source.Client == nil {
		return blockVersion{}, nil, false, fmt.Errorf("no task source for graph %q", graphName)
	}
	if err := graph.Refresh(ctx, source.Client); err != nil {
		return blockVersion{}, nil, false, err
	}
	pageName := data.PageOf[id]
	pageUUID := pageUUIDFor(data, graphName, pageName)
	tree, err := source.Client.Tree(ctx, pageUUID, pageName)
	if err != nil {
		return blockVersion{}, nil, false, err
	}
	if block, path := findBlockWithPath(tree, id); block != nil {
		if currentPage, pageErr := source.Client.Page(ctx, pageUUID, pageName); pageErr == nil && currentPage != nil &&
			currentPage.Name != "" && currentPage.Name != pageName {
			pageName = currentPage.Name
			if currentPage.UUID != "" {
				pageUUID = currentPage.UUID
			}
		}
		return blockVersionFromBlock(id, graphName, pageName, pageUUID, path, block), block, true, nil
	}
	missing := blockVersion{ID: id, Graph: graphName, Page: pageName, PageUUID: pageUUID, UUID: id}
	pages, err := source.Client.Pages(ctx)
	if err != nil {
		return missing, nil, false, nil
	}
	for _, p := range pages {
		if p == nil || (p.Name == pageName && p.UUID == pageUUID) {
			continue
		}
		otherTree, treeErr := source.Client.Tree(ctx, p.UUID, p.Name)
		if treeErr != nil {
			continue
		}
		if block, path := findBlockWithPath(otherTree, id); block != nil {
			return blockVersionFromBlock(id, graphName, p.Name, p.UUID, path, block), block, true, nil
		}
	}
	return missing, nil, false, nil
}

func (m Model) fetchCurrentVersion(ctx context.Context, data Data, id string) (blockVersion, bool, error) {
	if m.ops.fetchBlock != nil {
		current, found, err := m.ops.fetchBlock(ctx, data, id)
		if err != nil {
			return blockVersion{}, false, err
		}
		loaded := loadedBlockVersion(data, id)
		if !found {
			return blockVersion{ID: id, Graph: loaded.Graph, Page: loaded.Page, PageUUID: loaded.PageUUID, UUID: loaded.UUID}, false, nil
		}
		loaded.Content = current
		return loaded, true, nil
	}
	fetch := m.ops.fetchVersion
	if fetch == nil {
		fetch = fetchBlockVersion
	}
	return fetch(ctx, data, id)
}

func blockFromVersion(id string, v blockVersion) *graph.Block {
	uuid := v.UUID
	if uuid == "" {
		uuid = id
	}
	return &graph.Block{
		UUID:       uuid,
		Content:    v.Content,
		Marker:     v.Marker,
		Properties: v.Properties,
	}
}

func dataWithExpectedBlock(data Data, id string, expected blockVersion) Data {
	blocks := make(map[string]*graph.Block, len(data.Blocks)+1)
	for key, block := range data.Blocks {
		blocks[key] = block
	}
	blocks[id] = blockFromVersion(id, expected)
	data.Blocks = blocks
	return data
}

func (m Model) conflictVersion() blockVersion {
	if m.conflictRemoteVersion.ID != "" || m.conflictRemoteVersion.Content != "" {
		return m.conflictRemoteVersion
	}
	v := loadedBlockVersion(m.data, m.selectedID)
	v.Content = m.conflictRemote
	return v
}

func conflictVersionNotes(loaded, remote blockVersion) []string {
	if loaded.ID == "" && remote.ID == "" {
		return nil
	}
	var notes []string
	if loaded.Content == remote.Content {
		if loaded.Marker != remote.Marker {
			notes = append(notes, fmt.Sprintf("marker: %s -> %s", markerLabel(loaded.Marker), markerLabel(remote.Marker)))
		}
		if !reflect.DeepEqual(loaded.Properties, remote.Properties) {
			notes = append(notes, "native properties: "+changedPropertySummary(loaded.Properties, remote.Properties))
		}
	}
	var identity []string
	if loaded.UUID != remote.UUID {
		identity = append(identity, fmt.Sprintf("block %s -> %s", markerLabel(loaded.UUID), markerLabel(remote.UUID)))
	}
	if loaded.Page != remote.Page || loaded.PageUUID != remote.PageUUID {
		identity = append(identity, fmt.Sprintf("page %s -> %s", markerLabel(loaded.Page), markerLabel(remote.Page)))
	}
	if len(loaded.ParentPath) != len(remote.ParentPath) {
		identity = append(identity, "parent changed")
	} else {
		for i := range loaded.ParentPath {
			if loaded.ParentPath[i] != remote.ParentPath[i] {
				identity = append(identity, "parent changed")
				break
			}
		}
	}
	if len(identity) > 0 {
		notes = append(notes, "target identity: "+strings.Join(identity, ", "))
	}
	return notes
}

func markerLabel(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "(none)"
	}
	return value
}

func changedPropertySummary(loaded, remote map[string]any) string {
	keys := make([]string, 0, len(loaded)+len(remote))
	seen := make(map[string]bool)
	for key := range loaded {
		seen[key] = true
		keys = append(keys, key)
	}
	for key := range remote {
		if !seen[key] {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		before, beforeOK := loaded[key]
		after, afterOK := remote[key]
		if beforeOK == afterOK && reflect.DeepEqual(before, after) {
			continue
		}
		left := "(none)"
		if beforeOK {
			left = fmt.Sprint(before)
		}
		right := "(none)"
		if afterOK {
			right = fmt.Sprint(after)
		}
		parts = append(parts, fmt.Sprintf("%s %s -> %s", key, left, right))
		if len(parts) == 3 {
			break
		}
	}
	if len(parts) == 0 {
		return "changed"
	}
	return strings.Join(parts, ", ")
}
