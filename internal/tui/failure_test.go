package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
	tasksqlite "github.com/aries1980/lodo/internal/sqlite"
)

func taskDataForFailure(update func(context.Context, string, string) error) Data {
	data := testData()
	data.Tasks = []model.Task{{ID: "task-1", Text: "Write the note", Duration: 30 * time.Minute}}
	data.Sources = []run.Source{{Name: "", Client: &modelTestClient{update: update}}}
	return data
}

func TestFailureStatesHaveDistinctTitlesAndHints(t *testing.T) {
	t.Run("validation without time-map issue", func(t *testing.T) {
		m := modelForTest(context.Background(), taskDataForFailure(nil), nil)
		m.selectedID = "task-1"
		path := writeTempTask(t, "TODO Write the note\nduration:: banana")
		next, _ := m.Update(editorFinishedMsg{id: "task-1", path: path})
		view := next.(Model).View().Content
		if !strings.Contains(view, "Validation failed") {
			t.Fatalf("validation title missing:\n%s", view)
		}
		if strings.Contains(view, "fix time-map") {
			t.Fatalf("bad-duration validation offered time-map fix:\n%s", view)
		}
		if !strings.Contains(view, "esc: discard") {
			t.Fatalf("discard hint missing:\n%s", view)
		}
	})

	t.Run("validation with time-map issue", func(t *testing.T) {
		m := modelForTest(context.Background(), taskDataForFailure(nil), nil)
		m.selectedID = "task-1"
		path := writeTempTask(t, "TODO Write the note\nduration:: 30m\ntime-map:: nope")
		next, _ := m.Update(editorFinishedMsg{id: "task-1", path: path})
		view := next.(Model).View().Content
		if !strings.Contains(view, "Validation failed") || !strings.Contains(view, "t: fix time-map") {
			t.Fatalf("time-map validation view:\n%s", view)
		}
	})

	t.Run("editor failed", func(t *testing.T) {
		m := modelForTest(context.Background(), taskDataForFailure(nil), nil)
		m.state = stateInvalid
		m.selectedID = "task-1"
		m.editedContent = "TODO Write the note\nduration:: 30m"
		path := writeTempTask(t, "TODO Write the note\nduration:: 45m")
		next, _ := m.Update(editorFinishedMsg{id: "task-1", path: path, err: errors.New("editor exited 2")})
		got := next.(Model)
		view := got.View().Content
		if got.state != stateEditorFailed || !strings.Contains(view, "Editor failed") || !strings.Contains(view, "editor exited 2") {
			t.Fatalf("editor failure state=%v view:\n%s", got.state, view)
		}
		if strings.Contains(view, "fix time-map") || !strings.Contains(view, "e: re-edit") || !strings.Contains(view, "esc: discard") {
			t.Fatalf("editor failure hints wrong:\n%s", view)
		}
	})

	t.Run("save failed", func(t *testing.T) {
		m := modelForTest(context.Background(), taskDataForFailure(nil), nil)
		m.selectedID = "task-1"
		next, _ := m.Update(saveFinishedMsg{id: "task-1", content: "TODO Write the note\nduration:: 45m", err: errors.New("backend offline")})
		got := next.(Model)
		view := got.View().Content
		if got.state != stateSaveFailed || !strings.Contains(view, "Save failed") || !strings.Contains(view, "backend offline") {
			t.Fatalf("save failure state=%v view:\n%s", got.state, view)
		}
		if !strings.Contains(view, "retry save") || strings.Contains(view, "fix time-map") {
			t.Fatalf("save failure hints wrong:\n%s", view)
		}
	})

	t.Run("reload failed", func(t *testing.T) {
		m := modelForTest(context.Background(), taskDataForFailure(nil), func(context.Context) (Data, error) {
			return Data{}, errors.New("Logseq unavailable")
		})
		m.state = stateSaving
		next, cmd := m.Update(saveFinishedMsg{id: "task-1"})
		if cmd == nil {
			t.Fatal("save completed without reload command")
		}
		next, _ = next.Update(cmd())
		got := next.(Model)
		view := got.View().Content
		if got.state != stateReloadFailed || !strings.Contains(view, "Save completed, but reload failed") || !strings.Contains(view, "Logseq unavailable") || !strings.Contains(view, "retry reload") {
			t.Fatalf("reload failure state=%v view:\n%s", got.state, view)
		}
	})
}

func TestRetrySaveFromBackendFailure(t *testing.T) {
	for _, key := range []string{"s", "ctrl+s"} {
		t.Run(key, func(t *testing.T) {
			calls := 0
			m := modelForTest(context.Background(), taskDataForFailure(nil), nil)
			m.ops.fetchBlock = func(_ context.Context, data Data, id string) (string, bool, error) {
				return data.Blocks[id].Content, true, nil
			}
			m.ops.saveEdited = func(_ context.Context, _ Data, id, content string) tea.Cmd {
				calls++
				if calls == 1 {
					return func() tea.Msg {
						return saveFinishedMsg{id: id, content: content, err: errors.New("offline")}
					}
				}
				return func() tea.Msg {
					return saveFinishedMsg{id: id, content: content}
				}
			}
			path := writeTempTask(t, "TODO Write the note\nduration:: 45m\n# lodo-tui: hint")
			next, cmd := m.Update(editorFinishedMsg{id: "task-1", path: path})
			if cmd == nil {
				t.Fatal("valid edit returned no save command")
			}
			next, _ = next.Update(cmd())
			failed := next.(Model)
			if failed.state != stateSaveFailed {
				t.Fatalf("state after save error = %v, want save-failed", failed.state)
			}
			if failed.editedContent != "TODO Write the note\nduration:: 45m" {
				t.Fatalf("draft lost: %q", failed.editedContent)
			}
			var retryCmd tea.Cmd
			if key == "ctrl+s" {
				retryCmd = func() tea.Cmd {
					next, c := failed.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
					if next.(Model).state != stateSaving {
						t.Fatalf("state after ctrl+s retry = %v, want saving", next.(Model).state)
					}
					return c
				}()
			} else {
				var nextModel tea.Model
				nextModel, retryCmd = failed.Update(runeKey('s'))
				if nextModel.(Model).state != stateSaving {
					t.Fatalf("state after s retry = %v, want saving", nextModel.(Model).state)
				}
			}
			if retryCmd == nil {
				t.Fatal("retry returned no save command")
			}
			msg := retryCmd().(saveFinishedMsg)
			if msg.err != nil || calls != 2 {
				t.Fatalf("retry result = %+v calls=%d", msg, calls)
			}
			if msg.content != failed.editedContent {
				t.Fatalf("retry content = %q, want preserved draft %q", msg.content, failed.editedContent)
			}
		})
	}
}

func TestRetryNewTaskSavePreservesDestinationAndPageIdempotence(t *testing.T) {
	createCalls, pageCalls, appendCalls := 0, 0, 0
	client := &modelTestClient{
		createPage: func(_ context.Context, name string) (*graph.Page, error) {
			createCalls++
			if createCalls == 1 {
				return &graph.Page{Name: name}, nil
			}
			return nil, errors.New("page already exists")
		},
		page: func(_ context.Context, _, name string) (*graph.Page, error) {
			pageCalls++
			return &graph.Page{Name: name}, nil
		},
		appendBlock: func(_ context.Context, _, content string) (*graph.Block, error) {
			appendCalls++
			if appendCalls == 1 {
				return nil, errors.New("backend offline")
			}
			return &graph.Block{UUID: "new-retry"}, nil
		},
	}
	data := Data{
		Sources:      []run.Source{{Name: "local", Backend: tasksqlite.Backend, Client: client}},
		Inputs:       map[string]resolve.Input{"local": newItemTestInput("local", "Inbox", "Time Maps")},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, nil)
	m.creating = true
	m.newSource = "local"
	m.newPage = "Brand New"
	m.newPageNew = true
	m.editedContent = "TODO Retry task\nduration:: 30m"
	next, saveCmd := m.retrySave()
	m = next.(Model)
	if saveCmd == nil || m.state != stateSaving {
		t.Fatalf("retry save launch: state=%v cmd=%v", m.state, saveCmd != nil)
	}
	msg := saveCmd().(saveFinishedMsg)
	if msg.err == nil {
		t.Fatal("first save unexpectedly succeeded")
	}
	next, _ = m.Update(msg)
	failed := next.(Model)
	if failed.state != stateSaveFailed || !failed.creating || failed.newSource != "local" || failed.newPage != "Brand New" || !failed.newPageNew || failed.editedContent != "TODO Retry task\nduration:: 30m" {
		t.Fatalf("destination/draft not preserved: state=%v creating=%v source=%q page=%q new=%v draft=%q", failed.state, failed.creating, failed.newSource, failed.newPage, failed.newPageNew, failed.editedContent)
	}
	next, retryCmd := failed.Update(runeKey('s'))
	m = next.(Model)
	if retryCmd == nil || m.state != stateSaving {
		t.Fatalf("retry key: state=%v cmd=%v", m.state, retryCmd != nil)
	}
	retryMsg := retryCmd().(saveFinishedMsg)
	if retryMsg.err != nil || retryMsg.id != "new-retry" {
		t.Fatalf("retry result = %+v", retryMsg)
	}
	if createCalls != 2 || pageCalls != 1 || appendCalls != 2 {
		t.Fatalf("calls create=%d page=%d append=%d, want 2/1/2", createCalls, pageCalls, appendCalls)
	}
}

func TestSpinnerTicksAnimateDuringSaving(t *testing.T) {
	m := modelForTest(context.Background(), taskDataForFailure(nil), nil)
	m.selectedID = "task-1"
	m.state = stateSaving
	m.setTransientStatus("saving…")

	initCmd := m.Init()
	if initCmd == nil {
		t.Fatal("Init returned no spinner tick command")
	}
	before := m.spinner.View()
	next, tickCmd := m.Update(initCmd())
	saving := next.(Model)
	if tickCmd == nil {
		t.Fatal("spinner tick returned no follow-up command")
	}
	if saving.spinner.View() == before {
		t.Fatalf("spinner did not advance on tick: %q", saving.spinner.View())
	}
	view := saving.View().Content
	if !strings.Contains(view, "saving") || !strings.Contains(view, saving.spinner.View()) {
		t.Fatalf("animated spinner not shown while saving:\n%s", view)
	}
}

func TestProgressIndicatorDuringSaveAndReload(t *testing.T) {
	m := modelForTest(context.Background(), taskDataForFailure(nil), func(context.Context) (Data, error) {
		return taskDataForFailure(nil), nil
	})
	m.selectedID = "task-1"
	m.ops.fetchBlock = func(_ context.Context, data Data, id string) (string, bool, error) {
		return data.Blocks[id].Content, true, nil
	}
	m.ops.saveEdited = func(_ context.Context, _ Data, id, content string) tea.Cmd {
		return func() tea.Msg { return saveFinishedMsg{id: id, content: content} }
	}
	next, cmd := m.submitDraft("TODO Write the note\nduration:: 45m")
	saving := next.(Model)
	if saving.state != stateSaving {
		t.Fatalf("state = %v, want saving", saving.state)
	}
	savingView := saving.View().Content
	if !strings.Contains(savingView, "saving") || !strings.Contains(savingView, saving.spinner.View()) {
		t.Fatalf("saving progress not shown:\n%s", savingView)
	}
	next, reloadCmd := saving.Update(cmd())
	reloading := next.(Model)
	if reloading.state != stateSaving || reloading.status != "reloading…" {
		t.Fatalf("state/status after save = %v/%q", reloading.state, reloading.status)
	}
	reloadView := reloading.View().Content
	if !strings.Contains(reloadView, "reloading") || !strings.Contains(reloadView, reloading.spinner.View()) {
		t.Fatalf("reloading progress not shown:\n%s", reloadView)
	}
	if reloadCmd == nil {
		t.Fatal("save success returned no reload command")
	}
}

func TestCtrlCQuitsEveryFailureState(t *testing.T) {
	states := []state{stateInvalid, stateEditorFailed, stateSaveFailed, stateReloadFailed}
	for _, st := range states {
		m := modelForTest(context.Background(), testData(), nil)
		m.state = st
		next, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		if cmd == nil {
			t.Fatalf("ctrl+c in state %v returned no quit command", st)
		}
		if next.(Model).state != st {
			t.Fatalf("ctrl+c changed state %v -> %v", st, next.(Model).state)
		}
	}
}
