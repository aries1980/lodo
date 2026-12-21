// Package graph defines the backend-neutral task-source seam (ADR 0026).
//
// Every task backend (Logseq over its HTTP API, Google Keep via the
// official Workspace API or the unofficial personal-account sync protocol,
// a future SQLite store, …) implements Client: dumb query primitives with
// no domain logic. What to read (all pages, page properties, block trees)
// is decided by the caller (internal/run); the adapter's only job is
// faithful transport. Anything unparseable is left for the caller to
// report and skip, never guessed at.
//
// Page and Block are the canonical shapes. Backend adapters that have no
// native hierarchy (Keep, SQLite) synthesize them: one note or row set
// becomes one Page, one item or row becomes one Block (see
// internal/keep for the checklist-item-per-task mapping).
package graph

import (
	"context"
	"errors"
)

// Page is one page of the source: a named group of blocks. For Logseq it
// is a graph page; for Keep it is one note (selected by label); for a
// future SQLite backend it would be one task list.
type Page struct {
	// Name is the page's canonical name, e.g. "2026-10-15" or "Time Maps".
	Name string `json:"name"`
	// UUID is the page's id; empty when the backend has none.
	UUID string `json:"uuid,omitempty"`
	// Properties are the page's parsed properties, or nil. They are the
	// inheritance source for Tasks on the page.
	Properties map[string]any `json:"properties,omitempty"`
}

// Block is one block of a block tree. Tree endpoints return top-level
// blocks with their children nested recursively. Backends without native
// nesting return a flat tree (children nil); the resolver treats that as
// a page with no containers or sequential chains.
type Block struct {
	// UUID identifies the block across runs; it is a Task's identity.
	// Backends without stable per-item ids synthesize one (e.g. Keep uses
	// noteID/itemID) that must stay stable across runs.
	UUID string `json:"uuid"`
	// Content is the block's raw markdown: the text, a task marker,
	// property lines and logbook lines.
	Content string `json:"content"`
	// Marker is the block's task marker ("TODO", "DOING", …) present only
	// when the block carries one.
	Marker string `json:"marker,omitempty"`
	// Properties are the block's parsed property values, as the backend
	// typed them (strings, numbers, booleans, lists).
	Properties map[string]any `json:"properties,omitempty"`
	// PropsText are the same properties' raw text values, when the
	// backend exposes them; parsed Properties take precedence.
	PropsText map[string]any `json:"propertiesTextValues,omitempty"`

	// Children are the nested child blocks in sidecar order.
	Children []*Block `json:"children,omitempty"`
}

// Client reads from one task backend. One adapter per backend flavour.
// Implementations must be safe for concurrent use: callers may fetch
// independent pages at the same time, and the adapter must correlate the
// responses without shared mutable state.
//
// Reads are the whole loop, with explicit exceptions: the prompted
// bootstrap of a missing Time Maps page (internal/cli), and TUI edits,
// completions, and confirmed deletes, which go through the same adapter.
type Client interface {
	// Ping probes whether the backend answers at all. It is the
	// fail-early gate the CLI runs before calendar/store I/O.
	Ping(ctx context.Context) error
	// Pages lists every page in the source.
	Pages(ctx context.Context) ([]*Page, error)
	// Page returns one page's properties, or nil when the page does not
	// exist. uuid is the page id Pages reported, when the caller has
	// one; adapters that address pages by id use it to fetch directly,
	// and fall back to name when it is empty.
	Page(ctx context.Context, uuid, name string) (*Page, error)
	// Tree returns a page's block tree, top-level blocks with children
	// nested; nil when the page is empty or missing. uuid is as for
	// Page.
	Tree(ctx context.Context, uuid, name string) ([]*Block, error)

	// CreatePage creates a page with no blocks yet.
	CreatePage(ctx context.Context, name string) (*Page, error)
	// AppendBlock appends one top-level block to a page.
	AppendBlock(ctx context.Context, page, content string) (*Block, error)
	// UpdateBlock replaces a block's content in place.
	UpdateBlock(ctx context.Context, uuid, content string) error
	// DeleteBlock removes a block and its descendants.
	DeleteBlock(ctx context.Context, uuid string) error
	// InsertBlock inserts a block as the last child of its parent.
	InsertBlock(ctx context.Context, parentUUID, content string) (*Block, error)
	// SetBlockProperty sets one block property (e.g. default:: true).
	SetBlockProperty(ctx context.Context, uuid, key string, value any) error
}

// ConditionalWriter is optionally implemented by clients whose backend can
// apply an update or delete only while the block still holds the expected raw
// content, atomically with the write. The TUI rechecks the block before every
// save, completion, delete and override; on adapters that do not implement
// ConditionalWriter, a second writer changing the block between that recheck
// and the write can still be overwritten (a residual last-write-wins race).
type ConditionalWriter interface {
	// UpdateBlockIfUnchanged replaces a block's content only when its stored
	// content still equals expectedContent.
	UpdateBlockIfUnchanged(ctx context.Context, uuid, content, expectedContent string) error
	// DeleteBlockIfUnchanged removes a block and its descendants only when
	// its stored content still equals expectedContent.
	DeleteBlockIfUnchanged(ctx context.Context, uuid, expectedContent string) error
}

// DeleteDescendantReporter is optionally implemented by clients whose read
// Tree omits descendants that DeleteBlock also removes, such as Keep
// checklist items nested through superListItemId while reads flatten them.
// DeleteDescendants returns every descendant block DeleteBlock would remove
// for uuid from the client's current cache, excluding uuid itself, and
// whether that scope is known. A false ok means callers must treat the
// deletion impact as unknown, never as zero.
type DeleteDescendantReporter interface {
	DeleteDescendants(uuid string) (descendants []*Block, ok bool)
}

// ErrWriteConflict reports that a conditional write did not apply because the
// block was missing or its stored content no longer matched the expected
// content.
var ErrWriteConflict = errors.New("graph: block write conflict")

// Refresher is optionally implemented by clients that cache remote state.
// Refresh reloads the client's cache from the source once, before a TUI
// reload or a stale-write check reads it again.
type Refresher interface {
	Refresh(ctx context.Context) error
}

// Refresh forces a caching client to reload its source; stateless clients
// need no action.
func Refresh(ctx context.Context, client Client) error {
	if client == nil {
		return nil
	}
	r, ok := client.(Refresher)
	if !ok {
		return nil
	}
	return r.Refresh(ctx)
}

// WriteOutcome classifies a failed write by what the backend is known to
// have applied.
type WriteOutcome uint8

const (
	// WriteOutcomeFailed means the write definitely did not apply.
	WriteOutcomeFailed WriteOutcome = iota
	// WriteOutcomePartial means the primary write applied but a follow-up
	// step (such as a Status sync) failed.
	WriteOutcomePartial
	// WriteOutcomeUnknown means the request may have applied but no
	// definitive response arrived (for example, a lost response).
	WriteOutcomeUnknown
)

// WriteStepStatus is the follow-up step that syncs a DB task's Status
// property from its marker.
const WriteStepStatus = "status"

// WriteError carries the classified outcome and any assigned block ID of
// a failed write. Plain errors from write methods are definite failures.
type WriteError struct {
	Outcome WriteOutcome
	ID      string
	Step    string
	Err     error
}

func (e *WriteError) Error() string {
	if e == nil || e.Err == nil {
		return "write failed"
	}
	return e.Err.Error()
}

func (e *WriteError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// WriteRepairer is optionally implemented by clients that can complete a
// known outstanding write step for an existing block ID.
type WriteRepairer interface {
	RepairWrite(ctx context.Context, id, step, content string) error
}

// Walk visits every block in depth-first, top-to-bottom display order —
// the order the Outline shows and the source of Task.OutlineOrder.
// Iterative with a visited set so a corrupt or hand-built tree with a
// child cycle terminates instead of recursing forever.
func Walk(blocks []*Block, visit func(*Block) error) error {
	type frame struct {
		children []*Block
		index    int
	}
	seen := make(map[*Block]struct{})
	var stack []frame
	push := func(children []*Block) {
		stack = append(stack, frame{children: children})
	}
	push(blocks)
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		if top.index >= len(top.children) {
			stack = stack[:len(stack)-1]
			continue
		}
		b := top.children[top.index]
		top.index++
		if b == nil {
			continue
		}
		if _, ok := seen[b]; ok {
			continue
		}
		seen[b] = struct{}{}
		if err := visit(b); err != nil {
			return err
		}
		push(b.Children)
	}
	return nil
}
