package sqlite_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"uuid"

	_ "modernc.org/sqlite"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/parse"
	"github.com/aries1980/lodo/internal/sqlite"
)

func openRaw(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	return db
}

func execRaw(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

func TestOpenCreatesParentSchemaAndReopenPreserves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "data", "tasks.db")
	client, err := sqlite.Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat database: %v", err)
	}
	if info.Size() == 0 {
		t.Fatal("database file is empty")
	}
	if dirInfo, err := os.Stat(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	} else if perm := dirInfo.Mode().Perm(); perm&0o077 != 0 {
		t.Fatalf("database directory mode = %04o, want 0700", perm)
	}

	page, err := client.CreatePage(t.Context(), "Local")
	if err != nil {
		t.Fatalf("CreatePage: %v", err)
	}
	block, err := client.AppendBlock(t.Context(), page.Name, "TODO Write report\nduration:: 30m")
	if err != nil {
		t.Fatalf("AppendBlock: %v", err)
	}
	if err := client.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	db := openRaw(t, path)
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		t.Fatalf("user_version: %v", err)
	}
	if version != 1 {
		t.Fatalf("user_version = %d, want 1", version)
	}

	reopened, err := sqlite.Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = reopened.Close() }()
	tree, err := reopened.Tree(t.Context(), "", "Local")
	if err != nil {
		t.Fatalf("Tree after reopen: %v", err)
	}
	if len(tree) != 1 || tree[0].UUID != block.UUID || tree[0].Content != block.Content {
		t.Fatalf("reopened tree = %+v, want block %s content preserved", tree, block.UUID)
	}
}

func TestSchemaUUIDDefaultExpression(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.db")
	client, err := sqlite.Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	db := openRaw(t, path)
	execRaw(t, db, `INSERT INTO task_lists(name) VALUES('Manual')`)
	var listID string
	if err := db.QueryRow(`SELECT id FROM task_lists WHERE name='Manual'`).Scan(&listID); err != nil {
		t.Fatalf("manual list id: %v", err)
	}
	if _, err := uuid.Parse(listID); err != nil || len(listID) != 36 {
		t.Fatalf("manual list id = %q, want canonical UUID (%v)", listID, err)
	}
	execRaw(t, db, `INSERT INTO blocks(list_id, content) VALUES(?, ?)`, listID, "TODO Manual task\nduration:: 30m")
	var blockID string
	if err := db.QueryRow(`SELECT id FROM blocks WHERE list_id=?`, listID).Scan(&blockID); err != nil {
		t.Fatalf("manual block id: %v", err)
	}
	if _, err := uuid.Parse(blockID); err != nil || len(blockID) != 36 {
		t.Fatalf("manual block id = %q, want canonical UUID (%v)", blockID, err)
	}
	if _, err := parse.ParseDepends("((" + blockID + "))"); err != nil {
		t.Fatalf("depends with manual UUID: %v", err)
	}

	reopened, err := sqlite.Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = reopened.Close() }()
	tree, err := reopened.Tree(t.Context(), listID, "")
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	if len(tree) != 1 || tree[0].UUID != blockID {
		t.Fatalf("tree = %+v, want manual block %s", tree, blockID)
	}
	if tree[0].Marker != "TODO" || tree[0].PropsText["duration"] != "30m" {
		t.Fatalf("mapping = marker %q props %v", tree[0].Marker, tree[0].PropsText)
	}
}

func TestPagesPageAndTreeMapping(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.db")
	client, err := sqlite.Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = client.Close() }()

	work, err := client.CreatePage(t.Context(), "Work")
	if err != nil {
		t.Fatalf("CreatePage: %v", err)
	}
	if _, err := client.CreatePage(t.Context(), "Inbox"); err != nil {
		t.Fatalf("CreatePage Inbox: %v", err)
	}
	db := openRaw(t, path)
	execRaw(t, db, `INSERT INTO task_lists(id, name, properties) VALUES('11111111-1111-4111-8111-111111111111', 'Projects', '{"priority":"A","time-map":["deep-work"]}')`)

	pages, err := client.Pages(t.Context())
	if err != nil {
		t.Fatalf("Pages: %v", err)
	}
	if len(pages) != 3 {
		t.Fatalf("Pages = %+v, want 3", pages)
	}
	var projects *graph.Page
	for _, p := range pages {
		if p.Name == "Projects" {
			projects = p
		}
	}
	if projects == nil || projects.UUID != "11111111-1111-4111-8111-111111111111" {
		t.Fatalf("Projects page = %+v", projects)
	}
	if projects.Properties["priority"] != "A" {
		t.Fatalf("Projects properties = %+v, want priority A", projects.Properties)
	}

	byUUID, err := client.Page(t.Context(), work.UUID, "")
	if err != nil || byUUID == nil || byUUID.Name != "Work" {
		t.Fatalf("Page by uuid = %+v, err %v", byUUID, err)
	}
	byName, err := client.Page(t.Context(), "", "WORK")
	if err != nil || byName == nil || byName.UUID != work.UUID {
		t.Fatalf("Page by name = %+v, err %v", byName, err)
	}
	missing, err := client.Page(t.Context(), "", "Missing")
	if err != nil || missing != nil {
		t.Fatalf("missing Page = %+v, err %v, want nil/nil", missing, err)
	}

	first, err := client.AppendBlock(t.Context(), "Work", "TODO Write report\nduration:: 30m\npriority:: A")
	if err != nil {
		t.Fatalf("AppendBlock first: %v", err)
	}
	if first.Marker != "TODO" || first.PropsText["duration"] != "30m" {
		t.Fatalf("AppendBlock returned %+v", first)
	}
	second, err := client.AppendBlock(t.Context(), "Work", "Plain note")
	if err != nil {
		t.Fatalf("AppendBlock second: %v", err)
	}
	win1, err := client.InsertBlock(t.Context(), first.UUID, "Mon-Fri 09:00-12:00")
	if err != nil {
		t.Fatalf("InsertBlock win1: %v", err)
	}
	win2, err := client.InsertBlock(t.Context(), first.UUID, "Sat 10:00-12:00 yellow")
	if err != nil {
		t.Fatalf("InsertBlock win2: %v", err)
	}
	nested, err := client.InsertBlock(t.Context(), win1.UUID, "nested detail")
	if err != nil {
		t.Fatalf("InsertBlock nested: %v", err)
	}

	tree, err := client.Tree(t.Context(), work.UUID, "")
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	if len(tree) != 2 {
		t.Fatalf("roots = %d, want 2", len(tree))
	}
	if tree[0].UUID != first.UUID || tree[1].UUID != second.UUID {
		t.Fatalf("root order = %s, %s; want %s, %s", tree[0].UUID, tree[1].UUID, first.UUID, second.UUID)
	}
	if tree[1].Marker != "" || tree[1].PropsText != nil {
		t.Fatalf("plain note mapped as marker %q props %v", tree[1].Marker, tree[1].PropsText)
	}
	if tree[0].Marker != "TODO" || tree[0].PropsText["duration"] != "30m" || tree[0].PropsText["priority"] != "A" {
		t.Fatalf("first block mapping = %+v", tree[0])
	}
	if len(tree[0].Children) != 2 || tree[0].Children[0].UUID != win1.UUID || tree[0].Children[1].UUID != win2.UUID {
		t.Fatalf("children = %+v, want win1 then win2", tree[0].Children)
	}
	if len(tree[0].Children[0].Children) != 1 || tree[0].Children[0].Children[0].UUID != nested.UUID {
		t.Fatalf("nested child = %+v", tree[0].Children[0].Children)
	}

	missingTree, err := client.Tree(t.Context(), "", "Missing")
	if err != nil || missingTree != nil {
		t.Fatalf("missing Tree = %+v, err %v, want nil/nil", missingTree, err)
	}
}

func TestDeleteBlockRemovesSubtreeAndMissingFails(t *testing.T) {
	dir := t.TempDir()
	client, err := sqlite.Open(filepath.Join(dir, "tasks.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	page, err := client.CreatePage(t.Context(), "Work")
	if err != nil {
		t.Fatal(err)
	}
	parent, err := client.AppendBlock(t.Context(), page.Name, "TODO Parent\nduration:: 30m")
	if err != nil {
		t.Fatal(err)
	}
	child, err := client.InsertBlock(t.Context(), parent.UUID, "Child detail")
	if err != nil {
		t.Fatal(err)
	}
	other, err := client.AppendBlock(t.Context(), page.Name, "TODO Other\nduration:: 30m")
	if err != nil {
		t.Fatal(err)
	}
	if err := client.DeleteBlock(t.Context(), parent.UUID); err != nil {
		t.Fatalf("DeleteBlock: %v", err)
	}
	tree, err := client.Tree(t.Context(), page.UUID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 1 || tree[0].UUID != other.UUID {
		t.Fatalf("tree after delete = %+v, want only %s", tree, other.UUID)
	}
	raw := openRaw(t, filepath.Join(dir, "tasks.db"))
	var count int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM blocks WHERE id = ?`, child.UUID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("child rows after cascade = %d, want 0", count)
	}
	if err := client.DeleteBlock(t.Context(), parent.UUID); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("DeleteBlock missing err = %v, want not found", err)
	}
}

func TestWritesAndStableIdentityAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.db")
	client, err := sqlite.Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	page, err := client.CreatePage(t.Context(), "Work")
	if err != nil {
		t.Fatalf("CreatePage: %v", err)
	}
	if _, err := client.CreatePage(t.Context(), "work"); err == nil {
		t.Fatal("duplicate case-insensitive page name accepted")
	}
	task, err := client.AppendBlock(t.Context(), page.Name, "TODO Write report")
	if err != nil {
		t.Fatalf("AppendBlock: %v", err)
	}
	other, err := client.AppendBlock(t.Context(), page.Name, "TODO Depends\n")
	if err != nil {
		t.Fatalf("AppendBlock other: %v", err)
	}
	if err := client.UpdateBlock(t.Context(), task.UUID, "TODO Write report\nduration:: 30m"); err != nil {
		t.Fatalf("UpdateBlock: %v", err)
	}
	if err := client.SetBlockProperty(t.Context(), task.UUID, "duration", "45m"); err != nil {
		t.Fatalf("SetBlockProperty replace: %v", err)
	}
	if err := client.SetBlockProperty(t.Context(), task.UUID, "default", true); err != nil {
		t.Fatalf("SetBlockProperty bool: %v", err)
	}
	if err := client.SetBlockProperty(t.Context(), task.UUID, "order", 2); err != nil {
		t.Fatalf("SetBlockProperty number: %v", err)
	}
	if err := client.SetBlockProperty(t.Context(), other.UUID, "depends", "(("+task.UUID+"))"); err != nil {
		t.Fatalf("SetBlockProperty depends: %v", err)
	}
	// Newly added properties also work on an empty block.
	empty, err := client.AppendBlock(t.Context(), page.Name, "")
	if err != nil {
		t.Fatalf("AppendBlock empty: %v", err)
	}
	if err := client.SetBlockProperty(t.Context(), empty.UUID, "priority", "B"); err != nil {
		t.Fatalf("SetBlockProperty on empty block: %v", err)
	}

	if err := client.UpdateBlock(t.Context(), "missing-uuid", "x"); err == nil {
		t.Fatal("UpdateBlock missing block succeeded")
	}
	if _, err := client.InsertBlock(t.Context(), "missing-parent", "x"); err == nil {
		t.Fatal("InsertBlock missing parent succeeded")
	}
	if _, err := client.AppendBlock(t.Context(), "Missing Page", "x"); err == nil {
		t.Fatal("AppendBlock missing page succeeded")
	}
	if err := client.SetBlockProperty(t.Context(), "missing-uuid", "duration", "10m"); err == nil {
		t.Fatal("SetBlockProperty missing block succeeded")
	}
	if err := client.SetBlockProperty(t.Context(), task.UUID, "", "x"); err == nil {
		t.Fatal("SetBlockProperty empty key succeeded")
	}
	if err := client.SetBlockProperty(t.Context(), task.UUID, "duration", []string{"x"}); err == nil {
		t.Fatal("SetBlockProperty list value succeeded")
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := sqlite.Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = reopened.Close() }()
	tree, err := reopened.Tree(t.Context(), page.UUID, "")
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	if len(tree) != 3 {
		t.Fatalf("roots = %d, want 3", len(tree))
	}
	if tree[0].UUID != task.UUID || tree[1].UUID != other.UUID || tree[2].UUID != empty.UUID {
		t.Fatalf("UUIDs changed across reopen: %+v", tree)
	}
	if tree[0].PropsText["duration"] != "45m" || tree[0].PropsText["default"] != "true" || tree[0].PropsText["order"] != "2" {
		t.Fatalf("task props = %v", tree[0].PropsText)
	}
	if strings.Count(tree[0].Content, "duration::") != 1 {
		t.Fatalf("duration property duplicated: %q", tree[0].Content)
	}
	if _, err := parse.ParseDepends(tree[1].PropsText["depends"].(string)); err != nil {
		t.Fatalf("depends ref with generated UUID: %v", err)
	}
	if tree[2].Content != "priority:: B" {
		t.Fatalf("empty block content after property = %q", tree[2].Content)
	}
}

func TestTreeOrderingByPositionThenSeq(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.db")
	client, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	page, err := client.CreatePage(t.Context(), "Manual")
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	db := openRaw(t, path)
	// Insertion order b1, b3, b2; positions b2 and b3 tie at 1 and tie-break
	// by seq (b3 inserted before b2). Expected order: b1, b3, b2.
	execRaw(t, db, `INSERT INTO blocks(id, list_id, position, content) VALUES('b1', ?, 0, 'one')`, page.UUID)
	execRaw(t, db, `INSERT INTO blocks(id, list_id, position, content) VALUES('b3', ?, 1, 'three')`, page.UUID)
	execRaw(t, db, `INSERT INTO blocks(id, list_id, position, content) VALUES('b2', ?, 1, 'two')`, page.UUID)

	reopened, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	tree, err := reopened.Tree(t.Context(), "", "manual")
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	got := make([]string, 0, len(tree))
	for _, b := range tree {
		got = append(got, b.UUID)
	}
	want := []string{"b1", "b3", "b2"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

func TestTreeParentErrors(t *testing.T) {
	t.Run("missing parent", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "tasks.db")
		client, err := sqlite.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		page, err := client.CreatePage(t.Context(), "List")
		if err != nil {
			t.Fatal(err)
		}
		_ = client.Close()
		db := openRaw(t, path)
		execRaw(t, db, `PRAGMA foreign_keys = OFF`)
		execRaw(t, db, `INSERT INTO blocks(id, list_id, parent_id, content) VALUES('orphan', ?, 'missing', 'x')`, page.UUID)
		reopened, err := sqlite.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = reopened.Close() }()
		if _, err := reopened.Tree(t.Context(), page.UUID, ""); err == nil || !strings.Contains(err.Error(), "missing parent") {
			t.Fatalf("Tree error = %v, want missing parent", err)
		}
	})

	t.Run("cross-list parent", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "tasks.db")
		client, err := sqlite.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		a, err := client.CreatePage(t.Context(), "A")
		if err != nil {
			t.Fatal(err)
		}
		b, err := client.CreatePage(t.Context(), "B")
		if err != nil {
			t.Fatal(err)
		}
		parent, err := client.AppendBlock(t.Context(), a.Name, "parent")
		if err != nil {
			t.Fatal(err)
		}
		_ = client.Close()
		db := openRaw(t, path)
		execRaw(t, db, `INSERT INTO blocks(id, list_id, parent_id, content) VALUES('cross', ?, ?, 'x')`, b.UUID, parent.UUID)
		reopened, err := sqlite.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = reopened.Close() }()
		if _, err := reopened.Tree(t.Context(), b.UUID, ""); err == nil || !strings.Contains(err.Error(), "another task list") {
			t.Fatalf("Tree error = %v, want cross-list parent", err)
		}
	})

	t.Run("parent cycle", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "tasks.db")
		client, err := sqlite.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		page, err := client.CreatePage(t.Context(), "Cycle")
		if err != nil {
			t.Fatal(err)
		}
		_ = client.Close()
		db := openRaw(t, path)
		execRaw(t, db, `INSERT INTO blocks(id, list_id, content) VALUES('a', ?, 'a')`, page.UUID)
		execRaw(t, db, `INSERT INTO blocks(id, list_id, content) VALUES('b', ?, 'b')`, page.UUID)
		execRaw(t, db, `UPDATE blocks SET parent_id='b' WHERE id='a'`)
		execRaw(t, db, `UPDATE blocks SET parent_id='a' WHERE id='b'`)
		reopened, err := sqlite.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = reopened.Close() }()
		if _, err := reopened.Tree(t.Context(), page.UUID, ""); err == nil || !strings.Contains(err.Error(), "cycle") {
			t.Fatalf("Tree error = %v, want parent cycle", err)
		}
	})
}

func TestFutureSchemaVersionRejected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.db")
	client, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = client.Close()
	db := openRaw(t, path)
	execRaw(t, db, `PRAGMA user_version = 2`)
	if _, err := sqlite.Open(path); err == nil {
		t.Fatal("future schema version opened")
	} else if !strings.Contains(err.Error(), "schema version 2") || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("Open error = %q, want clear future-version explanation", err.Error())
	}
}

func TestConcurrentTreeReads(t *testing.T) {
	client, err := sqlite.Open(filepath.Join(t.TempDir(), "tasks.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	page, err := client.CreatePage(t.Context(), "Work")
	if err != nil {
		t.Fatal(err)
	}
	var parentIDs []string
	for i := range 5 {
		b, err := client.AppendBlock(t.Context(), page.Name, "TODO Task "+string(rune('A'+i))+"\nduration:: 30m")
		if err != nil {
			t.Fatal(err)
		}
		parentIDs = append(parentIDs, b.UUID)
		for range 3 {
			if _, err := client.InsertBlock(t.Context(), b.UUID, "child"); err != nil {
				t.Fatal(err)
			}
		}
	}
	var wg sync.WaitGroup
	errs := make(chan error, 32)
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 10 {
				tree, err := client.Tree(context.Background(), page.UUID, "")
				if err != nil {
					errs <- err
					return
				}
				if len(tree) != len(parentIDs) {
					errs <- sql.ErrNoRows
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Tree: %v", err)
	}
}

func TestVacuum(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.db")
	client, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	page, err := client.CreatePage(t.Context(), "Work")
	if err != nil {
		t.Fatal(err)
	}
	for range 50 {
		if _, err := client.AppendBlock(t.Context(), page.Name, "TODO Task\nduration:: 30m"); err != nil {
			t.Fatal(err)
		}
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}

	res, err := sqlite.Vacuum(t.Context(), path)
	if err != nil {
		t.Fatalf("Vacuum: %v", err)
	}
	if res.Path != path || res.BeforeBytes <= 0 || res.AfterBytes <= 0 {
		t.Fatalf("Vacuum result = %+v, want positive before/after sizes", res)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != res.AfterBytes {
		t.Fatalf("after size = %d, result says %d", info.Size(), res.AfterBytes)
	}
}

func TestVacuumMissingAndCorruptDoNotCreate(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.db")
	if _, err := sqlite.Vacuum(t.Context(), missing); err == nil {
		t.Fatal("Vacuum on missing file succeeded")
	} else if !strings.Contains(err.Error(), "not found") {
		t.Fatalf("missing error = %q, want not found", err.Error())
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("Vacuum created missing file: stat err %v", err)
	}

	corruptPath := filepath.Join(t.TempDir(), "corrupt.db")
	contents := []byte("this is not a sqlite database")
	if err := os.WriteFile(corruptPath, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlite.Vacuum(t.Context(), corruptPath); err == nil {
		t.Fatal("Vacuum on corrupt file succeeded")
	}
	after, err := os.ReadFile(corruptPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(contents) {
		t.Fatalf("corrupt file changed: %q", after)
	}
}
