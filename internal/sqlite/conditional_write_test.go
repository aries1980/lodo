package sqlite_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/sqlite"
)

func TestConditionalUpdateIsAtomic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.db")
	first, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Close() }()
	second, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = second.Close() }()
	page, err := first.CreatePage(t.Context(), "Work")
	if err != nil {
		t.Fatal(err)
	}
	block, err := first.AppendBlock(t.Context(), page.Name, "TODO Write report\nduration:: 30m")
	if err != nil {
		t.Fatal(err)
	}
	loaded := "TODO Write report\nduration:: 30m"
	if err := second.UpdateBlock(t.Context(), block.UUID, "TODO Write report\nduration:: 60m"); err != nil {
		t.Fatalf("second UpdateBlock: %v", err)
	}
	err = first.UpdateBlockIfUnchanged(t.Context(), block.UUID, "TODO Write report\nduration:: 45m", loaded)
	if !errors.Is(err, graph.ErrWriteConflict) {
		t.Fatalf("UpdateBlockIfUnchanged err = %v, want ErrWriteConflict", err)
	}
	tree, err := first.Tree(t.Context(), page.UUID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 1 || !strings.Contains(tree[0].Content, "duration:: 60m") {
		t.Fatalf("tree after rejected conditional update = %+v, want 60m preserved", tree)
	}
	if err := first.UpdateBlockIfUnchanged(t.Context(), block.UUID, "TODO Write report\nduration:: 45m", "TODO Write report\nduration:: 60m"); err != nil {
		t.Fatalf("matching UpdateBlockIfUnchanged: %v", err)
	}
	tree, err = first.Tree(t.Context(), page.UUID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 1 || !strings.Contains(tree[0].Content, "duration:: 45m") {
		t.Fatalf("tree after matching conditional update = %+v, want 45m", tree)
	}
	if err := first.UpdateBlockIfUnchanged(t.Context(), "missing", "x", loaded); !errors.Is(err, graph.ErrWriteConflict) {
		t.Fatalf("missing conditional update err = %v, want ErrWriteConflict", err)
	}
}

func TestConditionalDeleteIsAtomic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.db")
	first, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Close() }()
	second, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = second.Close() }()
	page, err := first.CreatePage(t.Context(), "Work")
	if err != nil {
		t.Fatal(err)
	}
	block, err := first.AppendBlock(t.Context(), page.Name, "TODO Write report\nduration:: 30m")
	if err != nil {
		t.Fatal(err)
	}
	if err := second.UpdateBlock(t.Context(), block.UUID, "TODO Write report\nduration:: 60m"); err != nil {
		t.Fatalf("second UpdateBlock: %v", err)
	}
	err = first.DeleteBlockIfUnchanged(t.Context(), block.UUID, "TODO Write report\nduration:: 30m")
	if !errors.Is(err, graph.ErrWriteConflict) {
		t.Fatalf("DeleteBlockIfUnchanged err = %v, want ErrWriteConflict", err)
	}
	tree, err := first.Tree(t.Context(), page.UUID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 1 || !strings.Contains(tree[0].Content, "duration:: 60m") {
		t.Fatalf("tree after rejected conditional delete = %+v, want row preserved", tree)
	}
	if err := first.DeleteBlockIfUnchanged(t.Context(), block.UUID, "TODO Write report\nduration:: 60m"); err != nil {
		t.Fatalf("matching DeleteBlockIfUnchanged: %v", err)
	}
	tree, err = first.Tree(t.Context(), page.UUID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 0 {
		t.Fatalf("tree after conditional delete = %+v, want empty", tree)
	}
	if err := first.DeleteBlockIfUnchanged(t.Context(), "missing", "x"); !errors.Is(err, graph.ErrWriteConflict) {
		t.Fatalf("missing conditional delete err = %v, want ErrWriteConflict", err)
	}
}

var _ = context.Background
