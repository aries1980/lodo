package personal

import (
	"context"
	"testing"
)

func TestDeleteDescendantsReportsNestedChecklistItems(t *testing.T) {
	fk := newFakeKeep()
	fk.seed(t, "notes/day", "LIST", "root", "Today", "", false, "")
	fk.seed(t, "notes/day/1", "LIST_ITEM", "notes/day", "", "TODO Parent\nduration:: 30m", false, "")
	fk.seed(t, "notes/day/2", "LIST_ITEM", "notes/day", "", "TODO Child\nduration:: 15m", false, "notes/day/1")
	fk.seed(t, "notes/day/3", "LIST_ITEM", "notes/day", "", "Checked grandchild", true, "notes/day/2")
	fk.seed(t, "notes/day/4", "LIST_ITEM", "notes/day", "", "TODO Sibling\nduration:: 10m", false, "")
	c := newTestClient(t, fk, "")
	ctx := context.Background()

	if _, err := c.Tree(ctx, "notes/day", "Today"); err != nil {
		t.Fatal(err)
	}
	descendants, ok := c.DeleteDescendants("notes/day#notes/day/1")
	if !ok {
		t.Fatal("DeleteDescendants unknown on synced cache")
	}
	if len(descendants) != 2 {
		t.Fatalf("descendants = %+v, want child and grandchild", descendants)
	}
	if descendants[0].UUID != "notes/day#notes/day/2" || descendants[1].UUID != "notes/day#notes/day/3" {
		t.Fatalf("descendant IDs = %q, %q", descendants[0].UUID, descendants[1].UUID)
	}
	if descendants[0].Marker != "TODO" || descendants[1].Marker != "DONE" {
		t.Fatalf("descendant markers = %q, %q", descendants[0].Marker, descendants[1].Marker)
	}

	c.mu.Lock()
	c.synced = false
	c.mu.Unlock()
	if _, ok := c.DeleteDescendants("notes/day#notes/day/1"); ok {
		t.Fatal("DeleteDescendants claimed knowledge on unsynced cache")
	}
}
