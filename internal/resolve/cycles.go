package resolve

import (
	"slices"

	"github.com/aries1980/lodo/internal/norm"
	"github.com/aries1980/lodo/internal/set"
)

// detectCycles reports dependency/chain cycles over Task-to-Task edges,
// ignoring unknown/sentinel entries.
func (r *resolver) detectCycles(graph *taskGraph) {
	res := graph.resolved
	adj := make(map[int][]int)
	for i := range res {
		for _, dep := range res[i].task.Depends {
			if j, ok := graph.byID[norm.ID(dep)]; ok {
				adj[i] = append(adj[i], j)
			}
		}
	}
	inCycle := findCycleNodes(len(res), adj)
	for i := range res {
		if inCycle.Has(i) {
			r.issueWithTarget(IssueDependencyCycle, taskContext(res[i].task),
				"depends:: / sequential-chain cycle involves this Task; Tasks in the cycle are left unscheduled",
				r.blockTarget(res[i].page, res[i].block))
		}
	}
}

// findCycleNodes returns the nodes on a dependency cycle via iterative DFS
// colouring: white unvisited, grey on the current stack, black done. When
// an edge hits a grey node, every node from that target up to the stack
// top is on a cycle. Iterative so a long dependency chain cannot overflow
// the goroutine stack.
func findCycleNodes(n int, adj map[int][]int) set.Set[int] {
	const (
		white = 0
		grey  = 1
		black = 2
	)
	colour := make([]int, n)
	inCycle := set.New[int]()
	var stack []int
	pos := make(map[int]int, n)
	type frame struct {
		node int
		next int
	}
	var call []frame
	for i := 0; i < n; i++ {
		if colour[i] != white {
			continue
		}
		call = append(call, frame{node: i})
		for len(call) > 0 {
			top := &call[len(call)-1]
			u := top.node
			if colour[u] == white {
				colour[u] = grey
				pos[u] = len(stack)
				stack = append(stack, u)
			}
			if top.next < len(adj[u]) {
				v := adj[u][top.next]
				top.next++
				if v < 0 || v >= n {
					continue
				}
				switch colour[v] {
				case white:
					call = append(call, frame{node: v})
				case grey:
					for _, node := range slices.Backward(stack[pos[v]:]) {
						inCycle.Add(node)
					}
				}
				continue
			}
			stack = stack[:len(stack)-1]
			delete(pos, u)
			colour[u] = black
			call = call[:len(call)-1]
		}
	}
	return inCycle
}
