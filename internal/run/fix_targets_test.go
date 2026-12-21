package run_test

import (
	"testing"
	"time"

	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
)

func TestRevalidateTimeMapsCarriesTaskTarget(t *testing.T) {
	tasks := []model.Task{{
		ID:       "task-1",
		Graph:    "personal",
		Page:     "Inbox",
		Text:     "Book train",
		Marker:   model.MarkerTODO,
		Duration: 30 * time.Minute,
		TimeMaps: []string{"nope"},
	}}
	issues := run.RevalidateTimeMaps(tasks, []model.TimeMap{{Slug: "deep-work"}}, "Time Maps", nil)
	if len(issues) != 1 || issues[0].Kind != resolve.IssueUnknownTimeMap {
		t.Fatalf("issues = %+v, want one unknown-time-map", issues)
	}
	want := resolve.IssueTarget{Source: "personal", Page: "Inbox", Block: "task-1"}
	if issues[0].Target == nil || *issues[0].Target != want {
		t.Fatalf("revalidated target = %+v, want %+v", issues[0].Target, want)
	}
}

func TestLoadGraphCarriesDurationlessTodoTarget(t *testing.T) {
	res, _, _, _, err := run.LoadGraph(t.Context(), graphSource("work", 0, fixtureWeek(), "deep-work"), "Time Maps", london)
	if err != nil {
		t.Fatalf("LoadGraph: %v", err)
	}
	found := false
	for _, is := range res.Issues {
		if is.Kind != resolve.IssueMissingDuration {
			continue
		}
		found = true
		want := resolve.IssueTarget{Source: "work", Page: "2026-11-09", Block: "t-note"}
		if is.Target == nil || *is.Target != want {
			t.Fatalf("missing-duration target = %+v, want %+v", is.Target, want)
		}
	}
	if !found {
		t.Fatalf("issues = %+v, want todo-missing-duration for t-note", res.Issues)
	}
}
