package resolve_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/aries1980/lodo/internal/logseq"
	"github.com/aries1980/lodo/internal/resolve"
)

func TestInternalTargetCarriedFromCreation(t *testing.T) {
	pages := []*logseq.Page{page("Inbox"), page("Time Maps")}
	trees := map[string][]*logseq.Block{
		"Time Maps": {
			props(block("map-deep", "Deep Work"), map[string]any{"default": true}),
		},
		"Inbox": {
			marked("TODO", "book", "TODO Book train"),
			props(marked("TODO", "dependent", "TODO Dependent work"), map[string]any{
				"duration": "30m",
				"depends":  "((99999999-9999-4999-8999-999999999999))",
			}),
			props(marked("TODO", "unknown-map", "TODO Bad map"), map[string]any{
				"duration": "20m",
				"time-map": "nope",
			}),
		},
	}
	res, err := resolve.Resolve(resolve.Input{
		Graph:        "personal",
		Pages:        pages,
		Trees:        trees,
		TimeMapsPage: "Time Maps",
		Location:     london,
	})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	byKind := map[string][]resolve.Issue{}
	for _, is := range res.Issues {
		byKind[is.Kind] = append(byKind[is.Kind], is)
	}
	missing := byKind[resolve.IssueMissingDuration]
	if len(missing) != 1 {
		t.Fatalf("missing-duration issues = %+v, want one for book", missing)
	}
	want := resolve.IssueTarget{Source: "personal", Page: "Inbox", Block: "book"}
	if missing[0].Target == nil || *missing[0].Target != want {
		t.Fatalf("missing-duration target = %+v, want %+v", missing[0].Target, want)
	}

	deps := byKind[resolve.IssueUnknownDependency]
	if len(deps) != 1 {
		t.Fatalf("unknown-dependency issues = %+v, want one for dependent", deps)
	}
	wantDep := resolve.IssueTarget{Source: "personal", Page: "Inbox", Block: "dependent"}
	if deps[0].Target == nil || *deps[0].Target != wantDep {
		t.Fatalf("unknown-dependency target = %+v, want referring block %+v", deps[0].Target, wantDep)
	}
	if deps[0].Target.Block == "99999999-9999-4999-8999-999999999999" {
		t.Fatalf("unknown-dependency target inferred referenced id from prose: %+v", deps[0].Target)
	}

	maps := byKind[resolve.IssueUnknownTimeMap]
	if len(maps) != 1 {
		t.Fatalf("unknown-time-map issues = %+v, want one", maps)
	}
	wantMap := resolve.IssueTarget{Source: "personal", Page: "Inbox", Block: "unknown-map"}
	if maps[0].Target == nil || *maps[0].Target != wantMap {
		t.Fatalf("unknown-time-map target = %+v, want %+v", maps[0].Target, wantMap)
	}

	raw, err := json.Marshal(missing[0])
	if err != nil {
		t.Fatalf("marshal issue: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal issue: %v", err)
	}
	if len(decoded) != 3 {
		t.Fatalf("issue JSON fields = %v, want only kind/context/detail", decoded)
	}
	for _, key := range []string{"kind", "context", "detail"} {
		if _, ok := decoded[key]; !ok {
			t.Fatalf("issue JSON missing %q: %s", key, raw)
		}
	}
	for _, key := range []string{"target", "Target", "source", "page", "block"} {
		if _, ok := decoded[key]; ok {
			t.Fatalf("issue JSON leaked internal target %q: %s", key, raw)
		}
	}
}

func TestPageMissingIDAndTimeMapsIssuesHaveNoTarget(t *testing.T) {
	t.Run("page-level and missing ID", func(t *testing.T) {
		pages := []*logseq.Page{page("Inbox", map[string]any{"priority": map[string]any{"bad": true}})}
		trees := map[string][]*logseq.Block{
			"Inbox": {
				marked("TODO", "", "TODO No uuid"),
			},
		}
		res, err := resolve.Resolve(resolve.Input{
			Graph:        "personal",
			Pages:        pages,
			Trees:        trees,
			TimeMapsPage: "Time Maps",
			Location:     london,
		})
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		seen := map[string]bool{}
		for _, is := range res.Issues {
			seen[is.Kind] = true
			if is.Kind == resolve.IssueMissingBlockID ||
				(is.Kind == resolve.IssueBadProperty && strings.HasPrefix(is.Context, "graph personal, page Inbox")) {
				if is.Target != nil {
					t.Fatalf("%s issue has target %+v, want guidance only", is.Kind, is.Target)
				}
			}
		}
		for _, kind := range []string{resolve.IssueMissingBlockID, resolve.IssueBadProperty, resolve.IssueMissingTimeMapsPage} {
			if !seen[kind] {
				t.Fatalf("issues = %+v, missing %s", res.Issues, kind)
			}
		}
	})

	t.Run("time maps issues", func(t *testing.T) {
		pages := []*logseq.Page{page("Time Maps")}
		trees := map[string][]*logseq.Block{
			"Time Maps": {
				block("map-bad", "!!!"),
				props(block("map-dup1", "Deep Work"), map[string]any{"default": "maybe"}),
				block("map-dup2", "Deep Work"),
			},
		}
		res, err := resolve.Resolve(resolve.Input{
			Graph:        "personal",
			Pages:        pages,
			Trees:        trees,
			TimeMapsPage: "Time Maps",
			Location:     london,
		})
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if len(res.Issues) == 0 {
			t.Fatal("expected Time Maps issues")
		}
		for _, is := range res.Issues {
			if is.Target != nil {
				t.Fatalf("Time Maps issue %s has target %+v, want guidance only", is.Kind, is.Target)
			}
		}
	})
}
