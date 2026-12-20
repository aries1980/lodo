package tui

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
	tasksqlite "github.com/aries1980/lodo/internal/sqlite"
	"github.com/aries1980/lodo/internal/theme"
)

func TestNewTaskEditorHintsIncludeGuidanceAndTimeMaps(t *testing.T) {
	path, _ := editorCmdFor(editorRequest{
		content:  newItemTemplate,
		create:   true,
		target:   "Work / Inbox",
		timeMaps: []string{"deep-work", "weekends"},
	})
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(path)
	text := string(raw)
	for _, want := range []string{
		"# lodo-tui: new task in Work / Inbox",
		"duration::",
		"time-map::",
		"priority::",
		"deadline::",
		"order::",
		"depends::",
		"# lodo-tui: time maps: deep-work, weekends",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("editor hint file missing %q:\n%s", want, text)
		}
	}
	clean := stripHintLines(text)
	if strings.Contains(clean, "lodo-tui:") || strings.Contains(clean, "deep-work") || strings.Contains(clean, "properties:") {
		t.Fatalf("hint guidance leaked into cleaned content:\n%s", clean)
	}
	if cleanNewContent(text) != cleanNewContent(newItemTemplate) {
		t.Fatalf("cleaned template changed:\n%q", cleanNewContent(text))
	}
	highlighted := Highlight(text, theme.For(theme.Monokai))
	if !strings.Contains(highlighted, "properties:") || !strings.Contains(highlighted, "\x1b[") {
		t.Fatalf("hint lines not rendered as hints:\n%s", highlighted)
	}
}

func TestNewTaskEditorRequestCarriesResolvedTimeMaps(t *testing.T) {
	data := Data{
		Sources:      []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: &modelTestClient{}}},
		Inputs:       map[string]resolve.Input{"local": newItemTestInput("local", "Inbox", "Time Maps")},
		TimeMaps:     []model.TimeMap{{Slug: "deep-work"}, {Slug: "weekends"}},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	var got editorRequest
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		got = req
		return "", nil
	}
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	_ = next
	if !got.create || got.content != newItemTemplate || got.target != "local / Inbox" {
		t.Fatalf("editor request = %+v", got)
	}
	if strings.Join(got.timeMaps, ",") != "deep-work,weekends" {
		t.Fatalf("editor request timeMaps = %#v", got.timeMaps)
	}
}

func TestConfiguredNewTaskTemplateUsedAndValidated(t *testing.T) {
	var appendedContent string
	appendCalls := 0
	client := &modelTestClient{appendBlock: func(_ context.Context, _, content string) (*graph.Block, error) {
		appendCalls++
		appendedContent = content
		return &graph.Block{UUID: "new-template"}, nil
	}}
	template := "TODO \nduration:: 30m\npriority:: A\n"
	input := newItemTestInput("local", "Inbox", "Time Maps")
	data := Data{
		Sources:         []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: client}},
		Inputs:          map[string]resolve.Input{"local": input},
		TimeMapsPage:    "Time Maps",
		Location:        time.UTC,
		NewTaskTemplate: template,
	}
	m := modelForTest(context.Background(), data, nil)
	var editorReq editorRequest
	paths := []string{
		writeTempTask(t, "TODO Broken task\nduration:: banana\npriority:: A"),
	}
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		editorReq = req
		path := paths[0]
		return path, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: path, create: req.create}
		}
	}
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	next, editorCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if editorCmd == nil || editorReq.content != template || !editorReq.create {
		t.Fatalf("configured template not used: content=%q create=%v cmd=%v", editorReq.content, editorReq.create, editorCmd != nil)
	}
	next, saveCmd := m.Update(editorCmd())
	invalid := next.(Model)
	if saveCmd != nil || invalid.state != stateInvalid || !strings.Contains(invalid.View().Content, "bad-property-value") {
		t.Fatalf("invalid template edit not blocked: state=%v cmd=%v\n%s", invalid.state, saveCmd != nil, invalid.View().Content)
	}
	if appendCalls != 0 {
		t.Fatalf("invalid template edit wrote: appends=%d", appendCalls)
	}
	validPath := writeTempTask(t, "TODO Custom task\nduration:: 45m\npriority:: A\n# lodo-tui: guidance")
	invalid.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		editorReq = req
		return validPath, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: validPath, create: req.create}
		}
	}
	next, editorCmd = invalid.Update(runeKey('e'))
	m = next.(Model)
	if editorCmd == nil {
		t.Fatal("re-edit did not launch editor")
	}
	next, saveCmd = m.Update(editorCmd())
	m = next.(Model)
	if saveCmd == nil {
		t.Fatalf("valid configured template edit blocked:\n%s", m.View().Content)
	}
	msg := saveCmd().(saveFinishedMsg)
	if msg.err != nil || msg.id != "new-template" {
		t.Fatalf("save message = %+v", msg)
	}
	if appendCalls != 1 || appendedContent != "TODO Custom task\nduration:: 45m\npriority:: A" {
		t.Fatalf("appended content=%q calls=%d", appendedContent, appendCalls)
	}
}
