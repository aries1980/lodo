package personal

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/keep"
	"github.com/aries1980/lodo/internal/norm"
)

// CreatePage creates an empty text note, which is how the Time Maps page is
// bootstrapped.
func (c *Client) CreatePage(ctx context.Context, name string) (*graph.Page, error) {
	if err := c.ensureSynced(ctx); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	id := newID(now)
	n, err := newNoteNode(id, name, now)
	if err != nil {
		return nil, fmt.Errorf("keep personal: create page %q: %w", name, err)
	}
	if err := c.writeLocked(ctx, n); err != nil {
		return nil, err
	}
	created := c.nodes[id]
	if created == nil {
		return nil, fmt.Errorf("keep personal: create page %q: Google did not return the note", name)
	}
	note := c.noteForLocked(created)
	return keep.NoteToPage(note), nil
}

// AppendBlock appends a checklist item to a list note, or a line to the text
// note used for Time Maps.
func (c *Client) AppendBlock(ctx context.Context, page, content string) (*graph.Block, error) {
	if err := c.ensureSynced(ctx); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	note, err := c.findNoteLocked("", page)
	if err != nil {
		return nil, err
	}
	if note == nil {
		return nil, fmt.Errorf("keep personal: append block: note %q not found", page)
	}
	if note.isList() {
		item, err := newItemNode(newID(c.now()), note.id, note.serverID, content, keep.CheckedFor(content), c.bottomSortLocked(note, ""), c.now())
		if err != nil {
			return nil, fmt.Errorf("keep personal: append block: %w", err)
		}
		if err := c.writeLocked(ctx, item); err != nil {
			return nil, err
		}
		return keep.ItemToBlock(note.id, keep.Item{ID: item.id, Text: content, Checked: keep.CheckedFor(content)}), nil
	}
	text := c.textLocked(note)
	if strings.TrimSpace(text) == "" {
		text = content
	} else {
		text += "\n" + content
	}
	if err := c.setTextNoteLocked(ctx, note, text); err != nil {
		return nil, err
	}
	tree := keep.ParseTextNote(note.id, text)
	if len(tree) == 0 {
		return nil, fmt.Errorf("keep personal: append block: note %q produced no outline", page)
	}
	last := tree[len(tree)-1]
	return &graph.Block{UUID: keep.TextUUID(note.id, keep.IndexOfTextBlock(tree, last)), Content: content}, nil
}

// UpdateBlock replaces one checklist item's text, or one block in the Time
// Maps outline.
func (c *Client) UpdateBlock(ctx context.Context, uuid, content string) error {
	if err := c.ensureSynced(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if noteID, index, ok := keep.SplitTextUUID(uuid); ok {
		note := c.nodes[noteID]
		if !c.noteVisibleLocked(note) || !note.isNote() {
			return fmt.Errorf("keep personal: update block %s: note not found", uuid)
		}
		text := c.textLocked(note)
		tree := keep.ParseTextNote(note.id, text)
		if !keep.ReplaceTextBlock(tree, index, content) {
			return fmt.Errorf("keep personal: update block %s: block not found", uuid)
		}
		return c.setTextNoteLocked(ctx, note, keep.RenderTextNote(tree))
	}
	_, item, err := c.findItemLocked(uuid)
	if err != nil {
		return err
	}
	if item == nil {
		return fmt.Errorf("keep personal: update block %s: item not found", uuid)
	}
	staged, err := item.clone()
	if err != nil {
		return fmt.Errorf("keep personal: update block %s: %w", uuid, err)
	}
	staged.setText(content)
	staged.setChecked(keep.CheckedFor(content))
	c.touch(staged)
	return c.writeLocked(ctx, staged)
}

// DeleteBlock removes one checklist item and its nested children, or one
// block and its children in the Time Maps outline.
func (c *Client) DeleteBlock(ctx context.Context, uuid string) error {
	if err := c.ensureSynced(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if noteID, index, ok := keep.SplitTextUUID(uuid); ok {
		note := c.nodes[noteID]
		if !c.noteVisibleLocked(note) || !note.isNote() {
			return fmt.Errorf("keep personal: delete block %s: note not found", uuid)
		}
		text := c.textLocked(note)
		tree := keep.ParseTextNote(note.id, text)
		tree, removed := keep.RemoveTextBlock(tree, index)
		if !removed {
			return fmt.Errorf("keep personal: delete block %s: block not found", uuid)
		}
		return c.setTextNoteLocked(ctx, note, keep.RenderTextNote(tree))
	}
	note, item, err := c.findItemLocked(uuid)
	if err != nil {
		return err
	}
	if item == nil {
		return fmt.Errorf("keep personal: delete block %s: block not found", uuid)
	}
	now := c.now()
	targets := []*node{item}
	seen := map[string]bool{item.id: true}
	for i := 0; i < len(targets); i++ {
		parent := targets[i]
		for _, n := range c.nodes {
			if !n.isItem() || n.parentID != note.id || n.deleted() || n.trashed() || seen[n.id] || n.superListItemID != parent.id {
				continue
			}
			seen[n.id] = true
			targets = append(targets, n)
		}
	}
	dirty := make([]*node, 0, len(targets))
	for _, n := range targets {
		staged, err := n.clone()
		if err != nil {
			return fmt.Errorf("keep personal: delete block %s: %w", uuid, err)
		}
		c.touch(staged)
		ts := staged.timestamps
		ts.Deleted = timestamp(now)
		staged.setTimestamps(ts)
		dirty = append(dirty, staged)
	}
	return c.writeLocked(ctx, dirty...)
}

// DeleteDescendants reports the nested descendants DeleteBlock would remove
// beneath uuid from the synced cache. Keep reads flatten checklist items, so
// the TUI uses this to count and show the real deletion scope before asking
// for confirmation. ok is false when the cache cannot answer.
func (c *Client) DeleteDescendants(uuid string) ([]*graph.Block, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.synced {
		return nil, false
	}
	if noteID, index, ok := keep.SplitTextUUID(uuid); ok {
		note := c.nodes[noteID]
		if !c.noteVisibleLocked(note) || !note.isNote() {
			return nil, false
		}
		tree := keep.ParseTextNote(note.id, c.textLocked(note))
		target := keep.FindTextBlock(tree, index)
		if target == nil {
			return nil, false
		}
		var out []*graph.Block
		seen := map[*graph.Block]bool{}
		var walk func([]*graph.Block)
		walk = func(blocks []*graph.Block) {
			for _, b := range blocks {
				if b == nil || seen[b] {
					continue
				}
				seen[b] = true
				out = append(out, &graph.Block{
					UUID:      b.UUID,
					Content:   b.Content,
					Marker:    keep.MarkerForText(b.Content),
					PropsText: b.PropsText,
				})
				walk(b.Children)
			}
		}
		walk(target.Children)
		return out, true
	}
	note, item, err := c.findItemLocked(uuid)
	if err != nil || item == nil {
		return nil, false
	}
	var out []*graph.Block
	seen := map[string]bool{item.id: true}
	queue := []*node{item}
	for len(queue) > 0 {
		parent := queue[0]
		queue = queue[1:]
		var children []*node
		for _, n := range c.nodes {
			if !n.isItem() || n.parentID != note.id || n.deleted() || n.trashed() || seen[n.id] || n.superListItemID != parent.id {
				continue
			}
			seen[n.id] = true
			children = append(children, n)
		}
		slices.SortFunc(children, func(a, b *node) int {
			if a.sortValue != b.sortValue {
				if a.sortValue > b.sortValue {
					return -1
				}
				return 1
			}
			return strings.Compare(a.id, b.id)
		})
		for _, child := range children {
			out = append(out, keep.ItemToBlock(note.id, keep.Item{ID: child.id, Text: child.text, Checked: child.checked}))
			queue = append(queue, child)
		}
	}
	return out, true
}

// InsertBlock inserts a block as the last child of its parent.
func (c *Client) InsertBlock(ctx context.Context, parentUUID, content string) (*graph.Block, error) {
	if err := c.ensureSynced(ctx); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if noteID, index, ok := keep.SplitTextUUID(parentUUID); ok {
		note := c.nodes[noteID]
		if !c.noteVisibleLocked(note) || !note.isNote() {
			return nil, fmt.Errorf("keep personal: insert block: note not found")
		}
		text := c.textLocked(note)
		tree := keep.ParseTextNote(note.id, text)
		child, childIndex, ok := keep.InsertTextBlockChild(tree, index, content)
		if !ok {
			return nil, fmt.Errorf("keep personal: insert block: parent %s not found", parentUUID)
		}
		if err := c.setTextNoteLocked(ctx, note, keep.RenderTextNote(tree)); err != nil {
			return nil, err
		}
		return &graph.Block{UUID: keep.TextUUID(note.id, childIndex), Content: child.Content}, nil
	}
	parentID := parentUUID
	if _, itemID, ok := keep.SplitItemID(parentUUID); ok {
		parentID = itemID
	}
	parent := c.nodes[parentID]
	if parent == nil {
		return nil, fmt.Errorf("keep personal: insert block: parent %s not found", parentUUID)
	}
	note := c.nodes[parent.parentID]
	if !c.noteVisibleLocked(note) || !note.topLevel() {
		return nil, fmt.Errorf("keep personal: insert block: parent %s has no note", parentUUID)
	}
	if note.isList() {
		parentItem := ""
		if parent.isItem() {
			parentItem = parent.id
		}
		item, err := newItemNode(newID(c.now()), note.id, note.serverID, content, keep.CheckedFor(content), c.bottomSortLocked(note, parentItem), c.now())
		if err != nil {
			return nil, fmt.Errorf("keep personal: insert block: %w", err)
		}
		if parentItem != "" {
			item.setSuperListItemID(parentItem)
		}
		if err := c.writeLocked(ctx, item); err != nil {
			return nil, err
		}
		return keep.ItemToBlock(note.id, keep.Item{ID: item.id, Text: content, Checked: keep.CheckedFor(content)}), nil
	}
	text := c.textLocked(note)
	if strings.TrimSpace(text) == "" {
		text = content
	} else {
		text += "\n" + content
	}
	if err := c.setTextNoteLocked(ctx, note, text); err != nil {
		return nil, err
	}
	tree := keep.ParseTextNote(note.id, text)
	if len(tree) == 0 {
		return nil, fmt.Errorf("keep personal: insert block: note %q produced no outline", note.title)
	}
	last := tree[len(tree)-1]
	return &graph.Block{UUID: keep.TextUUID(note.id, keep.IndexOfTextBlock(tree, last)), Content: content}, nil
}

// SetBlockProperty sets one block property, which on Keep is a text line.
func (c *Client) SetBlockProperty(ctx context.Context, uuid, key string, value any) error {
	if err := c.ensureSynced(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if noteID, index, ok := keep.SplitTextUUID(uuid); ok {
		note := c.nodes[noteID]
		if !c.noteVisibleLocked(note) || !note.isNote() {
			return fmt.Errorf("keep personal: set property: note not found")
		}
		text := c.textLocked(note)
		tree := keep.ParseTextNote(note.id, text)
		if !keep.SetTextBlockProperty(tree, index, key, value) {
			return fmt.Errorf("keep personal: set property: block %s not found", uuid)
		}
		return c.setTextNoteLocked(ctx, note, keep.RenderTextNote(tree))
	}
	_, item, err := c.findItemLocked(uuid)
	if err != nil {
		return err
	}
	if item == nil {
		return fmt.Errorf("keep personal: set property: block %s not found", uuid)
	}
	staged, err := item.clone()
	if err != nil {
		return fmt.Errorf("keep personal: set property: block %s: %w", uuid, err)
	}
	staged.setText(keep.SetItemProp(staged.text, key, value))
	c.touch(staged)
	return c.writeLocked(ctx, staged)
}

// writeLocked sends staged nodes through the changes endpoint and folds the
// server's response back into the cache. Cached nodes are never mutated
// before the acknowledgement; on failure the cache is marked unsynced so the
// next read refetches the authoritative state. The caller holds c.mu.
func (c *Client) writeLocked(ctx context.Context, dirty ...*node) (err error) {
	if !c.synced {
		if err := c.syncLocked(ctx); err != nil {
			return err
		}
	}
	nodes := make([]map[string]json.RawMessage, 0, len(dirty))
	newIDs := map[string]bool{}
	for _, n := range dirty {
		if n == nil {
			continue
		}
		if n.serverID == "" {
			newIDs[n.id] = true
		}
		nodes = append(nodes, n.raw)
	}
	req := changesRequest{
		Nodes:           nodes,
		ClientTimestamp: timestamp(c.now()),
		RequestHeader:   c.header(),
		TargetVersion:   c.version,
	}
	var out changesResponse
	if err := c.call(ctx, "/changes", req, &out); err != nil {
		c.synced = false
		return err
	}
	acknowledged := false
	defer func() {
		if !acknowledged {
			c.synced = false
		}
	}()
	if out.ForceFullResync {
		return fmt.Errorf("keep personal: Google requested a full resync before the write; retry the command")
	}
	if out.UpgradeRecommended {
		return fmt.Errorf("keep personal: Google asks the Keep client to upgrade; update Lodo or report issue #29")
	}
	if out.UserInfo != nil {
		c.labels = map[string]string{}
		for _, l := range out.UserInfo.Labels {
			if l.MainID != "" {
				c.labels[l.MainID] = l.Name
			}
		}
	}
	returned := make(map[string]bool, len(out.Nodes))
	for _, raw := range out.Nodes {
		if id := rawString(raw["id"]); id != "" {
			returned[id] = true
		}
		if err := c.applyNode(raw); err != nil {
			return err
		}
	}
	if version := strings.TrimSpace(out.ToVersion); version != "" {
		c.version = version
	}
	if out.Truncated {
		if err := c.syncLocked(ctx); err != nil {
			return err
		}
		if err := c.verifyNewIDsLocked(newIDs); err != nil {
			return err
		}
		acknowledged = true
		return nil
	}
	for _, n := range dirty {
		if n == nil || returned[n.id] {
			continue
		}
		existing, ok := c.nodes[n.id]
		if !ok {
			continue
		}
		if err := existing.apply(cloneRaw(n.raw)); err != nil {
			return err
		}
	}
	if err := c.verifyNewIDsLocked(newIDs); err != nil {
		return err
	}
	acknowledged = true
	return nil
}

func (c *Client) verifyNewIDsLocked(newIDs map[string]bool) error {
	for id := range newIDs {
		n := c.nodes[id]
		if n == nil || n.serverID == "" {
			return fmt.Errorf("keep personal: Google did not return a server id for new node %s", id)
		}
	}
	return nil
}

func (c *Client) findNoteLocked(uuid, name string) (*node, error) {
	if strings.TrimSpace(uuid) != "" {
		n := c.nodes[uuid]
		if !c.noteVisibleLocked(n) {
			return nil, nil
		}
		return n, nil
	}
	want := norm.ID(name)
	var found *node
	dups := 0
	for _, n := range c.nodes {
		if !c.noteVisibleLocked(n) {
			continue
		}
		if norm.ID(noteTitle(n)) == want {
			found = n
			dups++
		}
	}
	if dups > 1 {
		return nil, fmt.Errorf("keep personal: %d notes titled %q; titles must be unique within a source", dups, name)
	}
	return found, nil
}

func (c *Client) findItemLocked(uuid string) (*node, *node, error) {
	noteID, itemID, ok := keep.SplitItemID(uuid)
	if !ok {
		return nil, nil, fmt.Errorf("keep personal: %s: not a Keep item id", uuid)
	}
	note := c.nodes[noteID]
	item := c.nodes[itemID]
	if !c.noteVisibleLocked(note) || !note.isList() ||
		item == nil || !item.isItem() || item.parentID != noteID || item.deleted() || item.trashed() {
		return nil, nil, nil
	}
	return note, item, nil
}

func (c *Client) textCarrierLocked(note *node) *node {
	var children []*node
	for _, n := range c.nodes {
		if n.isItem() && n.parentID == note.id && !n.deleted() && !n.trashed() {
			children = append(children, n)
		}
	}
	if len(children) == 0 {
		if note.text != "" {
			return note
		}
		return nil
	}
	best := children[0]
	for _, n := range children[1:] {
		if n.sortValue > best.sortValue || (n.sortValue == best.sortValue && n.id < best.id) {
			best = n
		}
	}
	return best
}

func (c *Client) setTextNoteLocked(ctx context.Context, note *node, text string) error {
	carrier := c.textCarrierLocked(note)
	if carrier == nil {
		item, err := newItemNode(newID(c.now()), note.id, note.serverID, text, false, newSort(), c.now())
		if err != nil {
			return fmt.Errorf("keep personal: write text note: %w", err)
		}
		return c.writeLocked(ctx, item)
	}
	staged, err := carrier.clone()
	if err != nil {
		return fmt.Errorf("keep personal: write text note: %w", err)
	}
	staged.setText(text)
	c.touch(staged)
	return c.writeLocked(ctx, staged)
}

func (c *Client) touch(n *node) {
	ts := n.timestamps
	if ts.Kind == "" {
		ts.Kind = "notes#timestamps"
	}
	now := timestamp(c.now())
	ts.Updated = now
	ts.UserEdited = now
	if ts.Created == "" {
		ts.Created = now
	}
	n.setTimestamps(ts)
}

func (c *Client) bottomSortLocked(note *node, parentItem string) int64 {
	min := int64(0)
	found := false
	for _, n := range c.nodes {
		if !n.isItem() || n.parentID != note.id || n.deleted() || n.trashed() || n.superListItemID != parentItem {
			continue
		}
		if !found || n.sortValue < min {
			min = n.sortValue
			found = true
		}
	}
	if !found {
		return newSort()
	}
	return min - 10000
}
