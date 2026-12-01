package resolve

import (
	"fmt"
	"strings"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/norm"
	"github.com/aries1980/lodo/internal/set"
)

// candidate is one TODO/DOING block that may become a Task, with its
// root-first ancestor stack for inheritance and order chaining.
type candidate struct {
	page      *graph.Page
	block     *graph.Block
	ancestors []*graph.Block
}

// everyBlock is every block walked, for sequential order chaining.
type everyBlock struct {
	page      *graph.Page
	block     *graph.Block
	ancestors []*graph.Block
}

// blockCollection is the raw walk output: candidates plus every block and
// the DONE/CANCELLED UUID set (lower-cased) for depends validation.
type blockCollection struct {
	candidates []candidate
	all        []everyBlock
	doneSet    set.Set[string]
}

// collectPageDefaults records inheritable page defaults before the walk.
func (r *resolver) collectPageDefaults() {
	for _, page := range r.sortedPages() {
		if page == nil || page.Properties == nil {
			continue
		}
		pageProps := normPageProps(page)
		for _, key := range []string{"time-map", "priority", "plan-start", "plan-end", "order"} {
			raw, ok := pageProps[key]
			if !ok {
				continue
			}
			text, okT := propsText(raw)
			if !okT {
				r.issue(IssueBadProperty,
					r.pageContext(page.Name),
					fmt.Sprintf("%s:: has a malformed value the app parsed as %v; the page-level default is skipped", key, raw))
				continue
			}
			r.pageDefault(page.Name, key, text)
		}
	}
}

// collectCandidates walks every page but the Time Maps page depth-first,
// returning candidates in outline order (pages sorted, depth-first).
func (r *resolver) collectCandidates() blockCollection {
	var cands []candidate
	doneSet := set.New[string]()
	var all []everyBlock

	tmIdx := r.timeMapsIndex()
	for _, page := range r.sortedPages() {
		if idx := r.pageIndex(page.Name); idx == tmIdx {
			continue // the Time Maps page defines maps, never Tasks
		}
		tree := r.treeFor(page.Name)
		if tree == nil {
			continue
		}
		page := page
		// Iterative depth-first walk with a visited set: a corrupt or
		// hand-built tree with a child cycle must terminate instead of
		// recursing until the stack gives out. Ancestor stacks are
		// copied per node so sibling subtrees stay independent.
		type item struct {
			block     *graph.Block
			ancestors []*graph.Block
		}
		seen := make(map[*graph.Block]struct{})
		stack := make([]item, 0, len(tree))
		for i := len(tree) - 1; i >= 0; i-- {
			stack = append(stack, item{block: tree[i]})
		}
		for len(stack) > 0 {
			cur := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			block := cur.block
			ancestors := cur.ancestors
			if block == nil {
				continue
			}
			if _, ok := seen[block]; ok {
				continue
			}
			seen[block] = struct{}{}
			all = append(all, everyBlock{page: page, block: block, ancestors: append([]*graph.Block(nil), ancestors...)})
			marker := model.Marker(strings.ToUpper(strings.TrimSpace(block.Marker)))
			if marker == model.MarkerDONE || marker == model.MarkerCANCELLED {
				if id := norm.ID(block.UUID); id != "" {
					doneSet.Add(id)
				}
			}
			// Suppression: any DONE/CANCELLED ancestor hides the subtree.
			suppressed := false
			for _, ancestor := range ancestors {
				ancestorMarker := model.Marker(strings.ToUpper(strings.TrimSpace(ancestor.Marker)))
				if ancestorMarker == model.MarkerDONE || ancestorMarker == model.MarkerCANCELLED {
					suppressed = true
					break
				}
			}
			switch marker {
			case model.MarkerTODO, model.MarkerDOING:
				if !suppressed {
					cands = append(cands, candidate{page: page, block: block, ancestors: append([]*graph.Block(nil), ancestors...)})
				}
			}
			next := append(append([]*graph.Block(nil), ancestors...), block)
			for i := len(block.Children) - 1; i >= 0; i-- {
				stack = append(stack, item{block: block.Children[i], ancestors: next})
			}
		}
	}
	return blockCollection{candidates: cands, all: all, doneSet: doneSet}
}
