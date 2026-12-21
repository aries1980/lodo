package resolve

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/norm"
	"github.com/aries1980/lodo/internal/set"
)

// Input is the raw graph as read from the app plus how to interpret it,
// after the read strategy in logseq-integration.md: every page, the trees
// to walk, and the page the Time Maps live on.
type Input struct {
	// Graph is the source graph slug; empty in single-graph mode.
	Graph string
	// GraphOrder is the graph config index for deterministic cross-graph
	// ordering; 0 in single-graph mode.
	GraphOrder int
	// DefaultTimeMap is the graph-level fallback Time Map slug (already
	// slugified); empty means none. Explicit time-map:: on block, parent
	// or page wins over it; it wins over the global default:: true map.
	DefaultTimeMap string
	// Pages enumerates the graph's pages; Properties may carry inheritable
	// defaults for the blocks on the page.
	Pages []*graph.Page
	// Trees maps a page name (spelled as in Pages) to its block tree.
	Trees map[string][]*graph.Block
	// TimeMapsPage is the configured page name Time Maps are authored on
	// (graph.time_maps_page, default "Time Maps").
	TimeMapsPage string
	// Location is the scheduling timezone: Pins and org stamps resolve in
	// it.
	Location *time.Location
}

// PropertyProvenance records one effective property and where it came from.
type PropertyProvenance struct {
	Property  string `json:"property"`
	Value     string `json:"value,omitempty"`
	Source    string `json:"source"`              // direct, ancestor, page, graph-default, default-time-map, implicit
	SourceID  string `json:"source_id,omitempty"` // ancestor block UUID or page name when applicable
	Inherited bool   `json:"inherited"`
}

// TaskProvenance records effective/inherited properties for one Task.
type TaskProvenance struct {
	TaskID     string               `json:"task_id"`
	Properties []PropertyProvenance `json:"properties,omitempty"`
}

// Result is the resolved graph: everything the planner is fed (ADR 0006)
// plus the graph validation report check prints.
type Result struct {
	Tasks      []model.Task
	TimeMaps   []model.TimeMap
	Issues     []Issue
	Provenance map[string]TaskProvenance
}

// Resolve turns one graph Input into Tasks, Time Maps, validation Issues, and
// provenance for planner/CLI consumption (ADR 0006).
//
// Preconditions: in.Location must be non-nil (pins/org stamps resolve in it).
// Resolve is deterministic for a given Input, performs no I/O, and does not
// mutate Input. Parsing primitives owned by internal/parse are consumed rather
// than reimplemented; malformed/unparseable/ambiguous data is reported as Issues
// instead of guessed.
func Resolve(in Input) (Result, error) {
	if in.Location == nil {
		return Result{}, fmt.Errorf("resolve: location is required")
	}

	r := &resolver{in: in, mapSlugs: set.New[string](), pageProps: map[string]string{}, provenance: map[string]TaskProvenance{}}
	r.timeMaps()
	r.resolveTasks()
	return Result{Tasks: r.tasks, TimeMaps: r.maps, Issues: r.issues, Provenance: r.provenance}, nil
}

// resolver walks one Input, collecting the output.
type resolver struct {
	in Input

	issues     []Issue
	maps       []model.TimeMap
	mapSlugs   set.Set[string] // slug → a map defines it
	tasks      []model.Task
	pageProps  map[string]string // page\x00key → inherited default text
	provenance map[string]TaskProvenance
}

// issue appends one reported problem without a block target. The context
// stays plain ("page 2026-10-15, block …"); the check renderer inserts the
// separator.
func (r *resolver) issue(kind, context, detail string) {
	r.issues = append(r.issues, Issue{Kind: kind, Context: context, Detail: detail})
}

// issueWithTarget appends a problem carrying its internal block identity.
func (r *resolver) issueWithTarget(kind, context, detail string, target *IssueTarget) {
	r.issues = append(r.issues, Issue{Kind: kind, Context: context, Detail: detail, Target: target})
}

// blockTarget carries the source/page/block identity of a block issue. A
// block without a UUID is not a writable target.
func (r *resolver) blockTarget(page *graph.Page, block *graph.Block) *IssueTarget {
	if block == nil {
		return nil
	}
	id := strings.TrimSpace(block.UUID)
	if id == "" {
		return nil
	}
	pageName := ""
	if page != nil {
		pageName = page.Name
	}
	return &IssueTarget{Source: r.in.Graph, Page: pageName, Block: id}
}

// timeMapsIndex is the position of the Time Maps page in Pages, -1 when the
// graph does not have it.
func (r *resolver) timeMapsIndex() int {
	return r.pageIndex(r.in.TimeMapsPage)
}

// pageIndex matches a page by name case-insensitively (Logseq page names
// are case-insensitive), -1 when absent.
func (r *resolver) pageIndex(name string) int {
	want := norm.ID(name)
	for i, p := range r.in.Pages {
		if norm.ID(p.Name) == want {
			return i
		}
	}
	return -1
}

// treeFor finds the block tree of a case-insensitive page name.
func (r *resolver) treeFor(name string) []*graph.Block {
	want := norm.ID(name)
	for key, tree := range r.in.Trees {
		if norm.ID(key) == want {
			return tree
		}
	}
	return nil
}

// sortedPages orders pages so the walk is deterministic, whichever order
// the app enumerated them in.
func (r *resolver) sortedPages() []*graph.Page {
	pages := make([]*graph.Page, len(r.in.Pages))
	copy(pages, r.in.Pages)
	slices.SortFunc(pages, func(a, b *graph.Page) int {
		return cmp.Or(cmp.Compare(norm.ID(a.Name), norm.ID(b.Name)), cmp.Compare(a.Name, b.Name))
	})
	return pages
}

// graphPrefix prefixes Issue contexts in multi-graph mode so two graphs
// never report an identical "page X, block Y".
func (r *resolver) graphPrefix() string {
	if r.in.Graph == "" {
		return ""
	}
	return fmt.Sprintf("graph %s, ", r.in.Graph)
}

// pageContext locates a page for an Issue.
func (r *resolver) pageContext(name string) string {
	return fmt.Sprintf("%spage %s", r.graphPrefix(), name)
}

// blockContext locates a block for an Issue: the page and the block UUID.
func (r *resolver) blockContext(page *graph.Page, b *graph.Block) string {
	return fmt.Sprintf("%spage %s, block %s", r.graphPrefix(), page.Name, b.UUID)
}

// tmBlockContext locates a block on the Time Maps page.
func (r *resolver) tmBlockContext(b *graph.Block) string {
	return fmt.Sprintf("%spage %s, block %s", r.graphPrefix(), r.in.TimeMapsPage, b.UUID)
}

// taskContext locates a Task for an Issue.
func taskContext(t model.Task) string {
	if t.Graph != "" {
		return fmt.Sprintf("graph %s, task %s", t.Graph, t.ID)
	}
	return fmt.Sprintf("task %s", t.ID)
}
