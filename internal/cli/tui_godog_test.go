package cli

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/cucumber/godog"

	"github.com/aries1980/lodo/internal/config"
	"github.com/aries1980/lodo/internal/logseq"
	"github.com/aries1980/lodo/internal/run"
	"github.com/aries1980/lodo/internal/theme"
	"github.com/aries1980/lodo/internal/tui"
)

type tuiWorld struct {
	ctx context.Context
	t   testing.TB
	env *e2e

	cfg     config.Config
	sources []run.Source
	data    tui.Data
	model   tui.Model
	open    bool

	taskText string
	taskDur  string
	taskMap  string

	editorContent string
}

func (w *tuiWorld) reset() {
	if w.env != nil {
		w.env.Close()
		w.env = nil
	}
	w.open = false
	w.taskText = "Write report"
	w.taskDur = "30m"
	w.taskMap = ""
	w.editorContent = ""
}

const tuiTaskUUID = "11111111-1111-4111-8111-111111111111"

func (w *tuiWorld) taskBlocks() []*logseq.Block {
	props := map[string]any{}
	content := "TODO " + w.taskText
	if w.taskDur != "" {
		props["duration"] = w.taskDur
		content += "\nduration:: " + w.taskDur
	}
	if w.taskMap != "" {
		props["time-map"] = w.taskMap
		content += "\ntime-map:: " + w.taskMap
	}
	return []*logseq.Block{{
		UUID:       tuiTaskUUID,
		Content:    content,
		Marker:     "TODO",
		Properties: props,
	}}
}

func (w *tuiWorld) ensureHarness() error {
	if w.env != nil {
		return nil
	}
	env, err := newE2E(w.t, e2eOptions{Tasks: w.taskBlocks(), Maps: e2eMaps()})
	if err != nil {
		return err
	}
	w.env = env
	return nil
}

func (w *tuiWorld) openModel() error {
	if w.open {
		return nil
	}
	if err := w.ensureHarness(); err != nil {
		return err
	}
	opts := &options{config: w.env.Conf}
	cfg, creds, err := loadConfig(opts, configOverrides{})
	if err != nil {
		return err
	}
	sources, err := buildSources(w.ctx, cfg, creds)
	if err != nil {
		return err
	}
	data, err := tui.Load(w.ctx, cfg, sources)
	if err != nil {
		return err
	}
	w.cfg, w.sources, w.data = cfg, sources, data
	reload := func(ctx context.Context) (tui.Data, error) {
		next, err := tui.Load(ctx, w.cfg, w.sources)
		if err == nil {
			w.data = next
		}
		return next, err
	}
	w.model = tui.NewModel(w.ctx, data, reload, theme.For(theme.Concrete)).WithEditor(func(req tui.EditorRequest) (string, error) {
		if w.editorContent != "" {
			return w.editorContent, nil
		}
		return req.Content, nil
	})
	w.open = true
	return nil
}

func tuiKeyMsg(key string) (tea.KeyPressMsg, error) {
	switch key {
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEsc}, nil
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}, nil
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}, nil
	}
	runes := []rune(key)
	if len(runes) != 1 {
		return tea.KeyPressMsg{}, fmt.Errorf("unsupported TUI key %q", key)
	}
	return tea.KeyPressMsg{Code: runes[0], Text: string(runes[0])}, nil
}

func (w *tuiWorld) update(msg tea.Msg) error {
	for step := 0; step < 32; step++ {
		next, cmd := w.model.Update(msg)
		m, ok := next.(tui.Model)
		if !ok {
			return fmt.Errorf("TUI Update returned %T", next)
		}
		w.model = m
		if cmd == nil {
			return nil
		}
		result := cmd()
		if result == nil {
			return nil
		}
		if _, quit := result.(tea.QuitMsg); quit {
			return nil
		}
		if _, batch := result.(tea.BatchMsg); batch {
			return fmt.Errorf("unexpected batched TUI message")
		}
		msg = result
	}
	return fmt.Errorf("TUI command chain did not settle")
}

func (w *tuiWorld) sendKey(key string) error {
	if err := w.openModel(); err != nil {
		return err
	}
	msg, err := tuiKeyMsg(key)
	if err != nil {
		return err
	}
	return w.update(msg)
}

func (w *tuiWorld) view() (string, error) {
	if !w.open {
		return "", fmt.Errorf("TUI is not open")
	}
	return w.model.View().Content, nil
}

func (w *tuiWorld) editWith(content string) error {
	if err := w.openModel(); err != nil {
		return err
	}
	w.editorContent = content
	return w.sendKey("e")
}

func (w *tuiWorld) saveEdit(content string) error {
	return w.editWith(content)
}

func (w *tuiWorld) applyTimeMapFix(slug string) error {
	if err := w.openModel(); err != nil {
		return err
	}
	if err := w.sendKey("t"); err != nil {
		return err
	}
	target := 0
	if slug != "" {
		target = -1
		for i, candidate := range tui.TimeMapSlugs(&w.data) {
			if candidate == slug {
				target = i + 1
				break
			}
		}
		if target < 0 {
			return fmt.Errorf("time-map slug %q not in %v", slug, tui.TimeMapSlugs(&w.data))
		}
	}
	for range target {
		if err := w.sendKey("j"); err != nil {
			return err
		}
	}
	return w.sendKey("enter")
}

func (w *tuiWorld) assertSingleLogseqWrite(prefix string) error {
	if err := w.ensureHarness(); err != nil {
		return err
	}
	writes := w.env.Logseq.Writes()
	if len(writes) != 1 || !strings.HasPrefix(writes[0], prefix) {
		return fmt.Errorf("writes = %v, want one %s", writes, prefix)
	}
	return nil
}

func (w *tuiWorld) requireViewContains(text string) error {
	view, err := w.view()
	if err != nil {
		return err
	}
	if !strings.Contains(view, text) {
		return fmt.Errorf("TUI view missing %q:\n%s", text, view)
	}
	return nil
}

func registerTUISteps(s *godog.ScenarioContext, w *tuiWorld) {
	s.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w.reset()
		return ctx, nil
	})
	s.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		w.reset()
		return ctx, nil
	})

	s.Step(`^a TODO "([^"]+)" with duration "([^"]+)"$`, func(text, duration string) error {
		w.taskText = text
		w.taskDur = duration
		w.taskMap = ""
		return nil
	})
	s.Step(`^a durationless TODO "([^"]+)"$`, func(text string) error {
		w.taskText = text
		w.taskDur = ""
		w.taskMap = ""
		return nil
	})
	s.Step(`^a TODO "([^"]+)" with duration "([^"]+)" and time-map "([^"]+)"$`, func(text, duration, timeMap string) error {
		w.taskText = text
		w.taskDur = duration
		w.taskMap = timeMap
		return nil
	})
	s.Step(`^I save an edit changing duration to "([^"]+)"$`, func(duration string) error {
		return w.saveEdit("TODO " + w.taskText + "\nduration:: " + duration)
	})
	s.Step(`^I save an edit with duration "([^"]+)"$`, func(duration string) error {
		content := "TODO " + w.taskText + "\nduration:: " + duration
		if w.taskMap != "" {
			content += "\ntime-map:: " + w.taskMap
		}
		return w.saveEdit(content)
	})
	s.Step(`^I save an edit with time-map "([^"]+)"$`, func(timeMap string) error {
		return w.saveEdit("TODO " + w.taskText + "\nduration:: " + w.taskDur + "\ntime-map:: " + timeMap)
	})
	s.Step(`^I edit the task in the TUI with:$`, func(content string) error {
		return w.editWith(strings.TrimSpace(content))
	})
	s.Step(`^validation reports "([^"]+)"$`, func(kind string) error {
		view, err := w.view()
		if err != nil {
			return err
		}
		if !strings.Contains(view, "["+kind+"]") {
			return fmt.Errorf("TUI view missing validation issue %q:\n%s", kind, view)
		}
		return nil
	})
	s.Step(`^no Logseq writes occur$`, func() error {
		if err := w.ensureHarness(); err != nil {
			return err
		}
		if writes := w.env.Logseq.Writes(); len(writes) != 0 {
			return fmt.Errorf("Logseq writes = %v, want none", writes)
		}
		return nil
	})
	s.Step(`^Logseq received one update_block$`, func() error {
		return w.assertSingleLogseqWrite("update_block")
	})
	s.Step(`^Logseq received one remove_block$`, func() error {
		return w.assertSingleLogseqWrite("remove_block")
	})
	s.Step(`^Logseq received one append_block$`, func() error {
		return w.assertSingleLogseqWrite("append_block")
	})
	s.Step(`^no calendar writes occur$`, func() error {
		if err := w.ensureHarness(); err != nil {
			return err
		}
		if writes := w.env.Calendar.Writes(); len(writes) != 0 {
			return fmt.Errorf("calendar writes = %v, want none", writes)
		}
		return nil
	})
	s.Step(`^I apply the time-map dropdown fix "([^"]+)"$`, func(slug string) error {
		return w.applyTimeMapFix(slug)
	})
	s.Step(`^the edit validates$`, func() error {
		view, err := w.view()
		if err != nil {
			return err
		}
		if strings.Contains(view, "Validation failed") || strings.Contains(view, "Save failed") {
			return fmt.Errorf("edit did not validate:\n%s", view)
		}
		if !strings.Contains(view, "saved.") {
			return fmt.Errorf("accepted edit missing saved status:\n%s", view)
		}
		return nil
	})
	s.Step(`^saving writes one update_block$`, func() error {
		return w.assertSingleLogseqWrite("update_block")
	})
	s.Step(`^I press "([^"]+)" in the TUI$`, func(key string) error {
		return w.sendKey(key)
	})
	s.Step(`^the editor returns:$`, func(content string) error {
		w.editorContent = strings.TrimSpace(content)
		return nil
	})
	s.Step(`^the remote task changes to duration "([^"]+)"$`, func(duration string) error {
		if err := w.openModel(); err != nil {
			return err
		}
		if err := w.ensureHarness(); err != nil {
			return err
		}
		w.env.Logseq.MutateTask(tuiTaskUUID, "TODO "+w.taskText+"\nduration:: "+duration)
		return nil
	})
	s.Step(`^the TUI shows "([^"]+)"$`, func(text string) error {
		return w.requireViewContains(text)
	})
	s.Step(`^the TUI shows an empty task list$`, func() error {
		return w.requireViewContains("No tasks loaded.")
	})
	s.Step(`^the TUI is on the task list$`, func() error {
		view, err := w.view()
		if err != nil {
			return err
		}
		if !strings.Contains(view, "Tasks  sort: ") ||
			strings.Contains(view, "Validation failed") || strings.Contains(view, "Remote content changed") {
			return fmt.Errorf("TUI is not on the task list:\n%s", view)
		}
		return nil
	})
	s.Step(`^the saved block starts with "([^"]+)"$`, func(prefix string) error {
		if err := w.ensureHarness(); err != nil {
			return err
		}
		content := w.env.Logseq.TaskContent(tuiTaskUUID)
		if !strings.HasPrefix(content, prefix) {
			return fmt.Errorf("saved block = %q, want prefix %q", content, prefix)
		}
		return nil
	})
	s.Step(`^the saved block contains "([^"]+)"$`, func(text string) error {
		if err := w.ensureHarness(); err != nil {
			return err
		}
		content := w.env.Logseq.TaskContent(tuiTaskUUID)
		if !strings.Contains(content, text) {
			return fmt.Errorf("saved block = %q, want %q", content, text)
		}
		return nil
	})
	s.Step(`^the appended block contains "([^"]+)"$`, func(text string) error {
		if err := w.ensureHarness(); err != nil {
			return err
		}
		content := w.env.Logseq.LastAppendContent()
		if !strings.Contains(content, text) {
			return fmt.Errorf("appended block = %q, want %q", content, text)
		}
		return nil
	})
	s.Step(`^the appended block does not contain "([^"]+)"$`, func(text string) error {
		if err := w.ensureHarness(); err != nil {
			return err
		}
		content := w.env.Logseq.LastAppendContent()
		if strings.Contains(content, text) {
			return fmt.Errorf("appended block = %q, must not contain %q", content, text)
		}
		return nil
	})
}

func TestTUIBehavior(t *testing.T) {
	w := &tuiWorld{ctx: t.Context(), t: t}
	suite := godog.TestSuite{
		ScenarioInitializer: func(s *godog.ScenarioContext) {
			registerTUISteps(s, w)
		},
		Options: &godog.Options{
			Format:   "pretty",
			Paths:    []string{"../../test/behavior/tui"},
			TestingT: t,
		},
	}
	if suite.Run() != 0 {
		t.Fatal("godog tui suite failed")
	}
}
