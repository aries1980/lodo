package personal

import (
	"context"
	"strings"
	"testing"
)

func TestRefreshLoadsExternalEditOnce(t *testing.T) {
	fk := newFakeKeep()
	fk.seed(t, "notes/day", "LIST", "root", "Today", "", false, "")
	fk.seed(t, "notes/day/1", "LIST_ITEM", "notes/day", "", "TODO Write report\nduration:: 30m", false, "")
	c := newTestClient(t, fk, "")
	ctx := context.Background()

	tree, err := c.Tree(ctx, "notes/day", "Today")
	if err != nil || len(tree) != 1 || !strings.Contains(tree[0].Content, "duration:: 30m") {
		t.Fatalf("initial Tree = (%+v, %v), want duration 30m", tree, err)
	}
	syncedCalls := fk.changesCallCount()
	fk.updateNode("notes/day/1", map[string]any{"text": "TODO Write report\nduration:: 60m"})

	tree, err = c.Tree(ctx, "notes/day", "Today")
	if err != nil || len(tree) != 1 || !strings.Contains(tree[0].Content, "duration:: 30m") {
		t.Fatalf("synced Tree = (%+v, %v), want cached 30m before refresh", tree, err)
	}
	if got := fk.changesCallCount(); got != syncedCalls {
		t.Fatalf("cached Tree made %d extra sync call(s), want 0", got-syncedCalls)
	}

	if err := c.Refresh(ctx); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if got := fk.changesCallCount(); got != syncedCalls+1 {
		t.Fatalf("Refresh made %d sync call(s), want 1", got-syncedCalls)
	}
	tree, err = c.Tree(ctx, "notes/day", "Today")
	if err != nil || len(tree) != 1 || !strings.Contains(tree[0].Content, "duration:: 60m") {
		t.Fatalf("Tree after Refresh = (%+v, %v), want external edit 60m", tree, err)
	}
	if got := fk.changesCallCount(); got != syncedCalls+1 {
		t.Fatalf("Tree after Refresh made %d extra sync call(s), want 0", got-syncedCalls-1)
	}
}

func TestRefreshFailureDoesNotServeStaleCache(t *testing.T) {
	fk := newFakeKeep()
	fk.seed(t, "notes/day", "LIST", "root", "Today", "", false, "")
	fk.seed(t, "notes/day/1", "LIST_ITEM", "notes/day", "", "TODO Write report\nduration:: 30m", false, "")
	c := newTestClient(t, fk, "")
	ctx := context.Background()

	if tree, err := c.Tree(ctx, "notes/day", "Today"); err != nil || len(tree) != 1 {
		t.Fatalf("initial Tree = (%+v, %v)", tree, err)
	}
	fk.updateNode("notes/day/1", map[string]any{"text": "TODO Write report\nduration:: 60m"})
	fk.setFailChanges(true)
	if err := c.Refresh(ctx); err == nil {
		t.Fatal("Refresh succeeded with failing transport")
	}
	fk.setFailChanges(false)

	tree, err := c.Tree(ctx, "notes/day", "Today")
	if err != nil || len(tree) != 1 || !strings.Contains(tree[0].Content, "duration:: 60m") {
		t.Fatalf("Tree after failed Refresh = (%+v, %v), want fresh 60m", tree, err)
	}
}

func TestRejectedUpdateLeavesCacheUnchanged(t *testing.T) {
	fk := newFakeKeep()
	fk.seed(t, "notes/day", "LIST", "root", "Today", "", false, "")
	fk.seed(t, "notes/day/1", "LIST_ITEM", "notes/day", "", "TODO Write report\nduration:: 30m", false, "")
	c := newTestClient(t, fk, "")
	ctx := context.Background()
	if _, err := c.Tree(ctx, "notes/day", "Today"); err != nil {
		t.Fatal(err)
	}

	fk.setRejectWrites(true)
	if err := c.UpdateBlock(ctx, "notes/day#notes/day/1", "DONE Changed\nduration:: 45m"); err == nil {
		t.Fatal("rejected UpdateBlock succeeded")
	}

	c.mu.Lock()
	item := c.nodes["notes/day/1"]
	var text string
	checked := false
	if item != nil {
		text = item.text
		checked = item.checked
	}
	synced := c.synced
	c.mu.Unlock()
	if item == nil || text != "TODO Write report\nduration:: 30m" || checked {
		t.Fatalf("cached item mutated on rejected write: text=%q checked=%v", text, checked)
	}
	if synced {
		t.Fatal("rejected write left synced cache authoritative")
	}

	fk.setRejectWrites(false)
	tree, err := c.Tree(ctx, "notes/day", "Today")
	if err != nil || len(tree) != 1 || tree[0].Marker != "TODO" || !strings.Contains(tree[0].Content, "TODO Write report") {
		t.Fatalf("Tree after rejected write = (%+v, %v), want original item", tree, err)
	}
}

func TestRejectedDeleteLeavesCachedSubtree(t *testing.T) {
	fk := newFakeKeep()
	fk.seed(t, "notes/day", "LIST", "root", "Today", "", false, "")
	fk.seed(t, "notes/day/1", "LIST_ITEM", "notes/day", "", "TODO Parent\nduration:: 30m", false, "")
	fk.seed(t, "notes/day/2", "LIST_ITEM", "notes/day", "", "TODO Child\nduration:: 15m", false, "notes/day/1")
	c := newTestClient(t, fk, "")
	ctx := context.Background()
	if _, err := c.Tree(ctx, "notes/day", "Today"); err != nil {
		t.Fatal(err)
	}

	fk.setRejectWrites(true)
	if err := c.DeleteBlock(ctx, "notes/day#notes/day/1"); err == nil {
		t.Fatal("rejected DeleteBlock succeeded")
	}

	c.mu.Lock()
	parent := c.nodes["notes/day/1"]
	child := c.nodes["notes/day/2"]
	parentDeleted := parent == nil || parent.deleted()
	childDeleted := child == nil || child.deleted()
	synced := c.synced
	c.mu.Unlock()
	if parentDeleted || childDeleted {
		t.Fatalf("cached subtree mutated on rejected delete: parent=%v child=%v", parentDeleted, childDeleted)
	}
	if synced {
		t.Fatal("rejected delete left synced cache authoritative")
	}

	fk.setRejectWrites(false)
	tree, err := c.Tree(ctx, "notes/day", "Today")
	if err != nil || len(tree) != 2 {
		t.Fatalf("Tree after rejected delete = (%+v, %v), want both items", tree, err)
	}
}

func TestAmbiguousWriteFailureInvalidatesCache(t *testing.T) {
	fk := newFakeKeep()
	fk.seed(t, "notes/day", "LIST", "root", "Today", "", false, "")
	fk.seed(t, "notes/day/1", "LIST_ITEM", "notes/day", "", "TODO Write report\nduration:: 30m", false, "")
	c := newTestClient(t, fk, "")
	ctx := context.Background()
	if _, err := c.Tree(ctx, "notes/day", "Today"); err != nil {
		t.Fatal(err)
	}

	fk.setFailAfterApply(true)
	if err := c.UpdateBlock(ctx, "notes/day#notes/day/1", "DONE Changed\nduration:: 45m"); err == nil {
		t.Fatal("UpdateBlock succeeded with lost response")
	}
	fk.setFailAfterApply(false)

	tree, err := c.Tree(ctx, "notes/day", "Today")
	if err != nil || len(tree) != 1 || tree[0].Marker != "DONE" || !strings.Contains(tree[0].Content, "DONE Changed") {
		t.Fatalf("Tree after uncertain write = (%+v, %v), want server-applied DONE Changed", tree, err)
	}
}

func TestRejectedTextNoteWriteStagesCarrier(t *testing.T) {
	fk := newFakeKeep()
	fk.seed(t, "notes/tm", "NOTE", "root", "Time Maps", "Deep Work\n  default:: true", false, "")
	c := newTestClient(t, fk, "")
	ctx := context.Background()
	tree, err := c.Tree(ctx, "notes/tm", "Time Maps")
	if err != nil || len(tree) != 1 {
		t.Fatalf("initial Tree = (%+v, %v)", tree, err)
	}
	uuid := tree[0].UUID

	fk.setRejectWrites(true)
	if err := c.UpdateBlock(ctx, uuid, "Deep Work\npriority:: A"); err == nil {
		t.Fatal("rejected text-note UpdateBlock succeeded")
	}

	c.mu.Lock()
	note := c.nodes["notes/tm"]
	var text string
	if note != nil {
		text = note.text
	}
	c.mu.Unlock()
	if note == nil || text != "Deep Work\n  default:: true" {
		t.Fatalf("cached text note mutated on rejected write: %q", text)
	}

	fk.setRejectWrites(false)
	tree, err = c.Tree(ctx, "notes/tm", "Time Maps")
	if err != nil || len(tree) == 0 || strings.Contains(tree[0].Content, "priority:: A") {
		t.Fatalf("Tree after rejected text write = (%+v, %v), want original text", tree, err)
	}
}

func TestUnnamedNotesIdentity(t *testing.T) {
	ctx := context.Background()
	t.Run("Untitled page can be read and appended to", func(t *testing.T) {
		fk := newFakeKeep()
		fk.seed(t, "notes/untitled", "LIST", "root", "", "", false, "")
		fk.seed(t, "notes/untitled/1", "LIST_ITEM", "notes/untitled", "", "TODO Existing\nduration:: 30m", false, "")
		c := newTestClient(t, fk, "")

		pages, err := c.Pages(ctx)
		if err != nil || len(pages) != 1 || pages[0].Name != "Untitled" || pages[0].UUID != "notes/untitled" {
			t.Fatalf("Pages = (%+v, %v), want unnamed note as Untitled", pages, err)
		}
		tree, err := c.Tree(ctx, "notes/untitled", "Untitled")
		if err != nil || len(tree) != 1 {
			t.Fatalf("Tree by uuid = (%+v, %v), want item", tree, err)
		}
		block, err := c.AppendBlock(ctx, "Untitled", "TODO Added\nduration:: 15m")
		if err != nil || block == nil || block.UUID == "" {
			t.Fatalf("AppendBlock to Untitled = (%+v, %v), want new block", block, err)
		}
		tree, err = c.Tree(ctx, "notes/untitled", "Untitled")
		if err != nil || len(tree) != 2 {
			t.Fatalf("Tree after append = (%+v, %v), want 2 items", tree, err)
		}
	})

	t.Run("duplicate Untitled notes stay ambiguous", func(t *testing.T) {
		fk := newFakeKeep()
		fk.seed(t, "notes/a", "LIST", "root", "", "", false, "")
		fk.seed(t, "notes/b", "LIST", "root", "", "", false, "")
		c := newTestClient(t, fk, "")
		if _, err := c.Pages(ctx); err != nil {
			t.Fatalf("Pages: %v", err)
		}
		if _, err := c.AppendBlock(ctx, "Untitled", "TODO Added\nduration:: 15m"); err == nil || !strings.Contains(err.Error(), "2 notes titled") {
			t.Fatalf("AppendBlock duplicate Untitled err = %v, want duplicate title error", err)
		}
	})
}

func TestHiddenNotesRejectReadsAndWrites(t *testing.T) {
	ctx := context.Background()
	t.Run("archived note", func(t *testing.T) {
		fk := newFakeKeep()
		fk.seed(t, "notes/day", "LIST", "root", "Today", "", false, "")
		fk.seed(t, "notes/day/1", "LIST_ITEM", "notes/day", "", "TODO Write report\nduration:: 30m", false, "")
		fk.updateNode("notes/day", map[string]any{"isArchived": true})
		c := newTestClient(t, fk, "")

		tree, err := c.Tree(ctx, "notes/day", "Today")
		if err != nil || len(tree) != 0 {
			t.Fatalf("archived Tree = (%+v, %v), want missing", tree, err)
		}
		if err := c.UpdateBlock(ctx, "notes/day#notes/day/1", "DONE Changed\nduration:: 45m"); err == nil {
			t.Fatal("UpdateBlock succeeded on archived note")
		}
		if _, err := c.AppendBlock(ctx, "Today", "TODO Added\nduration:: 15m"); err == nil {
			t.Fatal("AppendBlock succeeded on archived note")
		}
	})

	t.Run("label-filtered note", func(t *testing.T) {
		fk := newFakeKeep()
		fk.labels = []labelNode{{MainID: "tag.lodo", Name: "lodo"}}
		fk.seed(t, "notes/hidden", "LIST", "root", "Hidden", "", false, "")
		fk.seed(t, "notes/hidden/1", "LIST_ITEM", "notes/hidden", "", "TODO Write report\nduration:: 30m", false, "")
		c := newTestClient(t, fk, "lodo")

		tree, err := c.Tree(ctx, "notes/hidden", "Hidden")
		if err != nil || len(tree) != 0 {
			t.Fatalf("filtered Tree = (%+v, %v), want missing", tree, err)
		}
		if err := c.UpdateBlock(ctx, "notes/hidden#notes/hidden/1", "DONE Changed\nduration:: 45m"); err == nil {
			t.Fatal("UpdateBlock succeeded on label-filtered note")
		}
		if err := c.DeleteBlock(ctx, "notes/hidden#notes/hidden/1"); err == nil {
			t.Fatal("DeleteBlock succeeded on label-filtered note")
		}
	})
}

func TestNoteTypeAndIdentityChecks(t *testing.T) {
	ctx := context.Background()
	t.Run("item operations reject text note", func(t *testing.T) {
		fk := newFakeKeep()
		fk.seed(t, "notes/tm", "NOTE", "root", "Time Maps", "Deep Work\n  default:: true", false, "")
		fk.seed(t, "notes/tm/i1", "LIST_ITEM", "notes/tm", "", "TODO Wrong\nduration:: 30m", false, "")
		c := newTestClient(t, fk, "")
		if err := c.UpdateBlock(ctx, "notes/tm#notes/tm/i1", "DONE Changed\nduration:: 30m"); err == nil {
			t.Fatal("UpdateBlock accepted item on text note")
		}
		if err := c.DeleteBlock(ctx, "notes/tm#notes/tm/i1"); err == nil {
			t.Fatal("DeleteBlock accepted item on text note")
		}
	})

	t.Run("text operations reject list note", func(t *testing.T) {
		fk := newFakeKeep()
		fk.seed(t, "notes/list", "LIST", "root", "Today", "text", false, "")
		c := newTestClient(t, fk, "")
		if err := c.UpdateBlock(ctx, "notes/list#L0", "Changed"); err == nil {
			t.Fatal("UpdateBlock accepted text block on list note")
		}
		if err := c.DeleteBlock(ctx, "notes/list#L0"); err == nil {
			t.Fatal("DeleteBlock accepted text block on list note")
		}
	})

	t.Run("item container identity mismatch", func(t *testing.T) {
		fk := newFakeKeep()
		fk.seed(t, "notes/a", "LIST", "root", "A", "", false, "")
		fk.seed(t, "notes/a/1", "LIST_ITEM", "notes/a", "", "TODO Task\nduration:: 30m", false, "")
		fk.seed(t, "notes/b", "LIST", "root", "B", "", false, "")
		c := newTestClient(t, fk, "")
		if _, err := c.Pages(ctx); err != nil {
			t.Fatal(err)
		}
		if err := c.UpdateBlock(ctx, "notes/b#notes/a/1", "DONE Changed\nduration:: 30m"); err == nil {
			t.Fatal("UpdateBlock accepted item from another note")
		}
		if err := c.DeleteBlock(ctx, "notes/b#notes/a/1"); err == nil {
			t.Fatal("DeleteBlock accepted item from another note")
		}
	})
}
