package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/aries1980/lodo/internal/logseq"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
	"github.com/aries1980/lodo/internal/theme"
)

func testData() Data {
	loc := time.UTC
	taskBlock := &logseq.Block{
		UUID:      "task-1",
		Content:   "TODO Write the note\nduration:: 30m",
		Marker:    "TODO",
		PropsText: map[string]any{"duration": "30m"},
	}
	mapBlock := &logseq.Block{
		UUID:       "map-1",
		Content:    "Deep Work",
		Properties: map[string]any{"default": true},
		Children:   []*logseq.Block{{UUID: "w-1", Content: "Mon-Fri 09:00-12:00"}},
	}
	input := resolve.Input{
		Pages:        []*logseq.Page{{Name: "2026-01-01"}, {Name: "Time Maps"}},
		Trees:        map[string][]*logseq.Block{"2026-01-01": {taskBlock}, "Time Maps": {mapBlock}},
		TimeMapsPage: "Time Maps",
		Location:     loc,
	}
	return Data{
		Blocks:       map[string]*logseq.Block{"task-1": taskBlock},
		PageOf:       map[string]string{"task-1": "2026-01-01"},
		GraphOf:      map[string]string{"task-1": ""},
		Inputs:       map[string]resolve.Input{"": input},
		Location:     loc,
		TimeMapsPage: "Time Maps",
	}
}

func TestValidateEditedKeepsValid(t *testing.T) {
	d := testData()
	task, issues, ok := ValidateEdited(&d, "task-1", "TODO Write the note edited\nduration:: 45m")
	if !ok {
		t.Fatalf("valid edit blocked: %+v", issues)
	}
	if task.Duration != 45*time.Minute {
		t.Fatalf("duration = %v, want 45m", task.Duration)
	}
	if task.Text != "Write the note edited" {
		t.Fatalf("text = %q", task.Text)
	}
}

func TestValidateEditedRejectsBadDuration(t *testing.T) {
	d := testData()
	_, issues, ok := ValidateEdited(&d, "task-1", "TODO Write the note\nduration:: banana")
	if ok {
		t.Fatal("banana duration must not validate")
	}
	found := false
	for _, is := range issues {
		if is.Kind == resolve.IssueBadProperty {
			found = true
		}
	}
	if !found {
		t.Fatalf("want bad-property-value, got %+v", issues)
	}
}

func TestValidateEditedRejectsUnknownTimeMapThenPatchFixes(t *testing.T) {
	d := testData()
	_, issues, ok := ValidateEdited(&d, "task-1", "TODO Write the note\nduration:: 30m\ntime-map:: nope")
	if ok {
		t.Fatal("unknown time-map must not validate")
	}
	found := false
	for _, is := range issues {
		if is.Kind == resolve.IssueUnknownTimeMap {
			found = true
		}
	}
	if !found {
		t.Fatalf("want unknown-time-map, got %+v", issues)
	}
	patched := PatchTimeMap("TODO Write the note\nduration:: 30m\ntime-map:: nope", "deep-work", false)
	if strings.Contains(patched, "nope") {
		t.Fatalf("patch must replace slug:\n%s", patched)
	}
	d2 := testData()
	_, _, ok = ValidateEdited(&d2, "task-1", patched)
	if !ok {
		t.Fatalf("patched to deep-work should validate (maps resolved from graph): %+v", issues)
	}
}

func TestValidateEditedAndNewAllowUnknownPropertyAsAdvisory(t *testing.T) {
	content := "TODO Write the note\nduration:: 45m\ncustom:: keep me"

	d := testData()
	input := d.Inputs[""]
	input.Trees = deepCopyTrees(input.Trees)
	for _, b := range input.Trees["2026-01-01"] {
		if b.UUID == "task-1" {
			b.Content = content
			b.Marker = "TODO"
			b.PropsText = map[string]any{"duration": "45m", "custom": "keep me"}
		}
	}
	res, err := resolve.Resolve(input)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	found := false
	for _, is := range res.Issues {
		if is.Kind == resolve.IssueUnknownProperty {
			found = true
		}
	}
	if !found {
		t.Fatalf("fixture produced no unknown-property issue: %+v", res.Issues)
	}

	task, issues, ok := ValidateEdited(&d, "task-1", content)
	if !ok || len(issues) != 0 || task.Duration != 45*time.Minute {
		t.Fatalf("ValidateEdited unknown property = (%+v, %+v, %v), want valid advisory edit", task, issues, ok)
	}

	newContent := "TODO New task\nduration:: 30m\ncustom:: keep me"
	task, issues, warnings, ok := ValidateNewWithWarnings(&d, "", "2026-01-01", newContent)
	if !ok || len(issues) != 0 || len(warnings) != 0 || task.Text != "New task" {
		t.Fatalf("ValidateNewWithWarnings unknown property = (%+v, %+v, %v, %v), want valid advisory new task", task, issues, warnings, ok)
	}
}

func TestValidateEditedDoesNotMatchLongerBlockIDPrefix(t *testing.T) {
	d := testData()
	target := &logseq.Block{
		UUID:    "listItems/1",
		Content: "TODO Target\nduration:: 30m",
		Marker:  "TODO",
	}
	other := &logseq.Block{
		UUID:    "listItems/10",
		Content: "TODO Other\nduration:: banana",
		Marker:  "TODO",
	}
	input := d.Inputs[""]
	input.Trees["2026-01-01"] = []*logseq.Block{target, other}
	d.Inputs[""] = input
	d.GraphOf = map[string]string{target.UUID: ""}

	_, issues, ok := ValidateEdited(&d, target.UUID, "TODO Target updated\nduration:: 45m")
	if !ok {
		t.Fatalf("issue for %q blocked %q: %+v", other.UUID, target.UUID, issues)
	}
}

func TestValidateEditedMissingBlockReturnsVisibleIssue(t *testing.T) {
	d := testData()
	delete(d.GraphOf, "task-1")

	_, issues, ok := ValidateEdited(&d, "task-1", "TODO Write the note\nduration:: 30m")
	if ok || len(issues) == 0 {
		t.Fatalf("ValidateEdited() = (%v, %v), want a visible validation failure", ok, issues)
	}
}

func TestIssueReferencesBlockMatchesContextAndDetailExactly(t *testing.T) {
	tests := []struct {
		name  string
		issue resolve.Issue
		want  bool
	}{
		{
			name:  "context exact",
			issue: resolve.Issue{Context: "page 2026-01-01, block listItems/1"},
			want:  true,
		},
		{
			name:  "detail exact",
			issue: resolve.Issue{Context: "block another", Detail: "depends:: listItems/1."},
			want:  true,
		},
		{
			name:  "longer id in context",
			issue: resolve.Issue{Context: "page 2026-01-01, block listItems/10"},
			want:  false,
		},
		{
			name:  "longer id in detail",
			issue: resolve.Issue{Context: "block another", Detail: "depends:: listItems/10"},
			want:  false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := issueReferencesBlock(tt.issue, "listItems/1"); got != tt.want {
				t.Fatalf("issueReferencesBlock() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestValidateEditedRejectsDemotionAndMissingDuration(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{name: "demote to DONE", content: "DONE Write the note\nduration:: 30m"},
		{name: "TODO without duration", content: "TODO Write the note"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := testData()
			_, issues, ok := ValidateEdited(&d, "task-1", tt.content)
			if ok || len(issues) == 0 {
				t.Fatalf("ValidateEdited() = (%v, %v), want a visible validation failure", ok, issues)
			}
		})
	}
}

func TestStripHintLinesStripsIndentedHints(t *testing.T) {
	content := "TODO Write the note\nduration:: 30m\n  # lodo-tui: editor hint"
	got := stripHintLines(content)
	if strings.Contains(got, "lodo-tui:") {
		t.Fatalf("hint line survived stripping:\n%s", got)
	}
	d := testData()
	_, issues, ok := ValidateEdited(&d, "task-1", content)
	if !ok {
		t.Fatalf("indented hint caused validation failure: %+v", issues)
	}
}

func TestValidateNewAddsTaskWithoutMutatingData(t *testing.T) {
	d := testData()
	before := len(d.Inputs[""].Trees["2026-01-01"])
	task, issues, ok := ValidateNew(&d, "", "2026-01-01", "TODO New task\nduration:: 1h\npriority:: A")
	if !ok {
		t.Fatalf("valid new task blocked: %+v", issues)
	}
	if task.Text != "New task" || task.Duration != time.Hour || task.Priority != "A" {
		t.Fatalf("resolved new task = %+v", task)
	}
	if got := len(d.Inputs[""].Trees["2026-01-01"]); got != before {
		t.Fatalf("input tree mutated: len = %d, want %d", got, before)
	}
}

func TestValidateNewAllowsNewPageWithoutMutatingData(t *testing.T) {
	d := testData()
	_, issues, ok := ValidateNew(&d, "", "Inbox", "TODO New task\nduration:: 30m")
	if !ok {
		t.Fatalf("new page blocked: %+v", issues)
	}
	if _, exists := d.Inputs[""].Trees["Inbox"]; exists {
		t.Fatal("input trees gained the new page")
	}
	for _, p := range d.Inputs[""].Pages {
		if p.Name == "Inbox" {
			t.Fatal("input pages gained the new page")
		}
	}
}

func TestValidateNewRejectsInvalidContent(t *testing.T) {
	tests := []struct {
		name    string
		page    string
		content string
	}{
		{name: "bad duration", page: "2026-01-01", content: "TODO New task\nduration:: banana"},
		{name: "missing duration", page: "2026-01-01", content: "TODO New task"},
		{name: "done marker", page: "2026-01-01", content: "DONE New task\nduration:: 30m"},
		{name: "unknown time-map", page: "2026-01-01", content: "TODO New task\nduration:: 30m\ntime-map:: nope"},
		{name: "time maps page", page: "Time Maps", content: "TODO New task\nduration:: 30m"},
		{name: "duplicate page case", page: "2026-01-01", content: "TODO New task\nduration:: 30m"},
	}
	d := testData()
	d.Inputs[""] = func() resolve.Input {
		in := d.Inputs[""]
		in.Trees["Duplicate"] = nil
		in.Pages = append(in.Pages, &logseq.Page{Name: "Other"})
		return in
	}()
	d.TimeMapsPage = "Time Maps"
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page := tt.page
			if tt.name == "duplicate page case" {
				page = "other"
			}
			_, issues, ok := ValidateNew(&d, "", page, tt.content)
			if ok || len(issues) == 0 {
				t.Fatalf("ValidateNew(%q, %q) = (%v, %v), want rejection", page, tt.content, ok, issues)
			}
		})
	}
}

func TestValidateNewRejectsUnknownBackend(t *testing.T) {
	d := testData()
	_, issues, ok := ValidateNew(&d, "missing", "2026-01-01", "TODO New task\nduration:: 30m")
	if ok || len(issues) == 0 {
		t.Fatalf("ValidateNew unknown backend = (%v, %v), want rejection", ok, issues)
	}
}

func TestValidateNewMatchesCanonicalPageWithWhitespace(t *testing.T) {
	tests := []struct {
		name string
		page string
	}{
		{name: "exact canonical", page: " Work "},
		{name: "trimmed", page: "Work"},
		{name: "case-insensitive trimmed", page: " work "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := testData()
			input := d.Inputs[""]
			input.Pages = append(input.Pages, &logseq.Page{Name: " Work "})
			input.Trees[" Work "] = []*logseq.Block{{
				UUID:      "existing-work",
				Content:   "TODO Existing\nduration:: 30m",
				Marker:    "TODO",
				PropsText: map[string]any{"duration": "30m"},
			}}
			d.Inputs[""] = input
			task, issues, ok := ValidateNew(&d, "", tt.page, "TODO New task\nduration:: 15m")
			if !ok {
				t.Fatalf("ValidateNew(%q) blocked: %+v", tt.page, issues)
			}
			if task.Text != "New task" || task.Duration != 15*time.Minute {
				t.Fatalf("resolved task = %+v", task)
			}
		})
	}
}

func TestValidateNewRejectsCaseInsensitiveDuplicateAfterTrim(t *testing.T) {
	d := testData()
	input := d.Inputs[""]
	input.Pages = append(input.Pages, &logseq.Page{Name: "Other"})
	d.Inputs[""] = input
	_, issues, ok := ValidateNew(&d, "", " other ", "TODO New task\nduration:: 30m")
	if ok || len(issues) == 0 {
		t.Fatalf("ValidateNew duplicate = (%v, %v), want rejection", ok, issues)
	}
}

func multiSourceValidationData(secondaryTimeMaps bool) Data {
	loc := time.UTC
	secondaryPages := []*logseq.Page{{Name: "Work"}}
	secondaryTask := &logseq.Block{
		UUID:      "secondary-task",
		Content:   "TODO Existing\nduration:: 30m",
		Marker:    "TODO",
		PropsText: map[string]any{"duration": "30m"},
	}
	secondaryTrees := map[string][]*logseq.Block{"Work": {secondaryTask}}
	if secondaryTimeMaps {
		secondaryPages = append(secondaryPages, &logseq.Page{Name: "Time Maps"})
		secondaryTrees["Time Maps"] = []*logseq.Block{{
			UUID:       "local-map",
			Content:    "Local Only",
			Properties: map[string]any{"default": true},
			Children:   []*logseq.Block{{UUID: "local-window", Content: "Mon-Fri 09:00-17:00"}},
		}}
	}
	return Data{
		Sources: []run.Source{{Name: "local"}, {Name: "work"}},
		Inputs: map[string]resolve.Input{
			"local": {
				Graph:        "local",
				Pages:        []*logseq.Page{{Name: "2026-01-01"}, {Name: "Time Maps"}},
				Trees:        map[string][]*logseq.Block{"2026-01-01": nil, "Time Maps": {{UUID: "map-1", Content: "Deep Work", Properties: map[string]any{"default": true}, Children: []*logseq.Block{{UUID: "w-1", Content: "Mon-Fri 09:00-12:00"}}}}},
				TimeMapsPage: "Time Maps",
				Location:     loc,
			},
			"work": {
				Graph:        "work",
				Pages:        secondaryPages,
				Trees:        secondaryTrees,
				TimeMapsPage: "Time Maps",
				Location:     loc,
			},
		},
		GraphOf:      map[string]string{"secondary-task": "work"},
		TimeMaps:     []model.TimeMap{{Slug: "deep-work", Default: true}},
		TimeMapsPage: "Time Maps",
		Location:     loc,
	}
}

func TestValidateNewUsesCanonicalTimeMapsForSecondarySource(t *testing.T) {
	t.Run("canonical map accepted without local Time Maps page", func(t *testing.T) {
		d := multiSourceValidationData(false)
		task, issues, ok := ValidateNew(&d, "work", "Work", "TODO New task\nduration:: 30m\ntime-map:: deep-work")
		if !ok {
			t.Fatalf("canonical time-map blocked on secondary source: %+v", issues)
		}
		if task.Text != "New task" {
			t.Fatalf("resolved task = %+v", task)
		}
	})

	t.Run("local-only map rejected", func(t *testing.T) {
		d := multiSourceValidationData(true)
		_, issues, ok := ValidateNew(&d, "work", "Work", "TODO New task\nduration:: 30m\ntime-map:: local-only")
		if ok || len(issues) == 0 {
			t.Fatalf("local-only time-map accepted on secondary source: ok=%v issues=%+v", ok, issues)
		}
		found := false
		for _, is := range issues {
			if is.Kind == resolve.IssueUnknownTimeMap {
				found = true
			}
		}
		if !found {
			t.Fatalf("want unknown-time-map, got %+v", issues)
		}
	})

	t.Run("canonical Time Maps page rejected despite source override", func(t *testing.T) {
		d := multiSourceValidationData(false)
		input := d.Inputs["work"]
		input.TimeMapsPage = "Work Maps"
		d.Inputs["work"] = input
		_, issues, ok := ValidateNew(&d, "work", "Time Maps", "TODO New task\nduration:: 30m")
		if ok || len(issues) == 0 {
			t.Fatalf("canonical Time Maps page accepted: ok=%v issues=%+v", ok, issues)
		}
	})
}

func TestValidateEditedUsesCanonicalTimeMapsForSecondarySource(t *testing.T) {
	t.Run("canonical map accepted without local Time Maps page", func(t *testing.T) {
		d := multiSourceValidationData(false)
		_, issues, ok := ValidateEdited(&d, "secondary-task", "TODO Existing\nduration:: 30m\ntime-map:: deep-work")
		if !ok {
			t.Fatalf("canonical time-map blocked on secondary source: %+v", issues)
		}
	})

	t.Run("local-only map rejected", func(t *testing.T) {
		d := multiSourceValidationData(true)
		_, issues, ok := ValidateEdited(&d, "secondary-task", "TODO Existing\nduration:: 30m\ntime-map:: local-only")
		if ok || len(issues) == 0 {
			t.Fatalf("local-only time-map accepted on secondary source: ok=%v issues=%+v", ok, issues)
		}
		found := false
		for _, is := range issues {
			if is.Kind == resolve.IssueUnknownTimeMap {
				found = true
			}
		}
		if !found {
			t.Fatalf("want unknown-time-map, got %+v", issues)
		}
	})
}

func TestHighlightPreservesRaw(t *testing.T) {
	in := "TODO **Write** the note\nduration:: 30m\n[[Link]] ((12345678-1234-1234-1234-123456789012))"
	out := Highlight(in, theme.For(theme.Concrete))
	if !strings.Contains(out, "**") {
		t.Fatalf("bold markers hidden:\n%s", out)
	}
	if !strings.Contains(out, "::") {
		t.Fatalf("prop separator hidden:\n%s", out)
	}
	if !strings.Contains(out, "duration") {
		t.Fatalf("prop key lost:\n%s", out)
	}
}

func TestHighlightStylesLowercaseMarkersVerbatim(t *testing.T) {
	th := theme.For(theme.Monokai)
	st := stylesFor(th)
	out := Highlight("todo Write the note\ndoing Do it", th)
	if !strings.Contains(out, st.todo.Render("todo")) {
		t.Fatalf("lowercase todo marker not highlighted:\n%s", out)
	}
	if !strings.Contains(out, st.doing.Render("doing")) {
		t.Fatalf("lowercase doing marker not highlighted:\n%s", out)
	}
	if strings.Contains(out, "TODO") || strings.Contains(out, "DOING") {
		t.Fatalf("marker case was rewritten:\n%s", out)
	}
}
