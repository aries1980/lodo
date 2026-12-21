package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/run"
)

func actionTestData(update func(context.Context, string, string) error, del func(context.Context, string) error) Data {
	data := testData()
	data.Tasks = []model.Task{{ID: "task-1", Text: "Write the note", Duration: 30 * time.Minute}}
	data.Sources = []run.Source{{Name: "", Client: &modelTestClient{update: update, delete: del}}}
	return data
}

func TestCompleteTaskFromListMarksDoneAndReloads(t *testing.T) {
	var updatedID, updatedContent string
	data := actionTestData(func(_ context.Context, id, content string) error {
		updatedID, updatedContent = id, content
		return nil
	}, nil)
	reloaded := data
	reloaded.Tasks = nil
	m := modelForTest(context.Background(), data, func(context.Context) (Data, error) {
		return reloaded, nil
	})
	m.ops.fetchBlock = func(_ context.Context, data Data, id string) (string, bool, error) {
		return data.Blocks[id].Content, true, nil
	}

	next, cmd := m.Update(runeKey('c'))
	confirm := next.(Model)
	if confirm.state != stateCompleteConfirm || cmd != nil {
		t.Fatalf("complete start: state=%v cmd=%v, want confirmation", confirm.state, cmd != nil)
	}
	view := confirm.View().Content
	for _, want := range []string{"Complete task", "Write the note", "y: complete", "esc/n: cancel"} {
		if !strings.Contains(view, want) {
			t.Fatalf("complete confirmation missing %q:\n%s", want, view)
		}
	}
	next, _ = confirm.Update(runeKey('n'))
	cancelled := next.(Model)
	if cancelled.state != stateList || updatedID != "" {
		t.Fatalf("cancel complete: state=%v updatedID=%q", cancelled.state, updatedID)
	}

	next, _ = m.Update(runeKey('c'))
	next, cmd = next.(Model).Update(runeKey('y'))
	completing := next.(Model)
	if completing.state != stateSaving || completing.status != "completing…" || cmd == nil {
		t.Fatalf("complete confirm: state=%v status=%q cmd=%v", completing.state, completing.status, cmd != nil)
	}
	msg, ok := cmd().(taskActionMsg)
	if !ok || msg.err != nil || msg.action != actionComplete || msg.text != "Write the note" {
		t.Fatalf("complete result = %#v", msg)
	}
	if updatedID != "task-1" || updatedContent != "DONE Write the note\nduration:: 30m" {
		t.Fatalf("update = id %q content %q", updatedID, updatedContent)
	}

	next, reloadCmd := completing.Update(msg)
	reloading := next.(Model)
	if reloading.state != stateSaving || reloading.status != "reloading…" || reloadCmd == nil {
		t.Fatalf("after complete: state=%v status=%q cmd=%v", reloading.state, reloading.status, reloadCmd != nil)
	}
	reloadMsg := reloadCmd().(reloadedMsg)
	if reloadMsg.err != nil {
		t.Fatalf("reload error = %v", reloadMsg.err)
	}
	next, _ = reloading.Update(reloadMsg)
	after := next.(Model)
	if after.state != stateList || after.status != `Completed "Write the note".` || after.statusPersistent {
		t.Fatalf("after reload: state=%v status=%q persistent=%v", after.state, after.status, after.statusPersistent)
	}
}

func TestCompleteTaskFromViewReturnsToList(t *testing.T) {
	data := actionTestData(func(context.Context, string, string) error { return nil }, nil)
	reloaded := data
	reloaded.Tasks = nil
	m := modelForTest(context.Background(), data, func(context.Context) (Data, error) {
		return reloaded, nil
	})
	m.ops.fetchBlock = func(_ context.Context, data Data, id string) (string, bool, error) {
		return data.Blocks[id].Content, true, nil
	}
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.state != stateView {
		t.Fatalf("state after enter = %v", m.state)
	}
	next, _ = m.Update(runeKey('c'))
	confirm := next.(Model)
	if confirm.state != stateCompleteConfirm {
		t.Fatalf("state after c from view = %v, want complete confirmation", confirm.state)
	}
	next, _ = confirm.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if next.(Model).state != stateView || next.(Model).selectedID != "task-1" {
		t.Fatalf("cancel complete from view: state=%v selected=%q", next.(Model).state, next.(Model).selectedID)
	}

	next, _ = m.Update(runeKey('c'))
	next, cmd := next.(Model).Update(runeKey('y'))
	if cmd == nil {
		t.Fatal("complete from view returned no command")
	}
	next, reloadCmd := next.(Model).Update(cmd())
	if reloadCmd == nil {
		t.Fatal("complete from view returned no reload command")
	}
	next, _ = next.(Model).Update(reloadCmd())
	after := next.(Model)
	if after.state != stateList || after.status != `Completed "Write the note".` {
		t.Fatalf("after complete from view: state=%v status=%q", after.state, after.status)
	}
}

func TestCompleteTaskFallbackPrependsDoneWithoutMarker(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "TODO prefix", in: "TODO Write report\nduration:: 30m", want: "DONE Write report\nduration:: 30m"},
		{name: "DOING prefix", in: "doing Write report\nduration:: 30m", want: "DONE Write report\nduration:: 30m"},
		{name: "no marker", in: "Write report\nduration:: 30m", want: "DONE Write report\nduration:: 30m"},
		{name: "Keep item", in: "Draft Q3 report\ntime-map:: deep-work", want: "DONE Draft Q3 report\ntime-map:: deep-work"},
		{name: "indented marker", in: "  TODO Write report\nduration:: 30m", want: "  DONE Write report\nduration:: 30m"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := completeTaskContent(tt.in)
			if !ok || got != tt.want {
				t.Fatalf("completeTaskContent(%q) = (%q, %v), want %q", tt.in, got, ok, tt.want)
			}
		})
	}
	for _, in := range []string{"", "   \n", "DONE Already done\nduration:: 30m", "CANCELLED No\nduration:: 30m"} {
		if got, ok := completeTaskContent(in); ok {
			t.Fatalf("completeTaskContent(%q) = %q, want rejection", in, got)
		}
	}
}

func TestCompleteTaskStaleGuardShowsConflictAndAborts(t *testing.T) {
	updateCalls := 0
	data := actionTestData(func(context.Context, string, string) error {
		updateCalls++
		return nil
	}, nil)
	m := modelForTest(context.Background(), data, nil)
	m.ops.fetchBlock = func(context.Context, Data, string) (string, bool, error) {
		return "TODO Write the note\nduration:: 60m", true, nil
	}
	next, _ := m.Update(runeKey('c'))
	next, cmd := next.(Model).Update(runeKey('y'))
	if cmd == nil {
		t.Fatal("complete returned no command")
	}
	msg, ok := cmd().(actionStaleMsg)
	if !ok || msg.action != actionComplete || !strings.Contains(msg.remote, "duration:: 60m") {
		t.Fatalf("stale complete result = %#v", cmd())
	}
	next, _ = next.(Model).Update(msg)
	conflict := next.(Model)
	if updateCalls != 0 || conflict.state != stateConflict || conflict.conflictAction != actionComplete || !conflict.statusPersistent || !strings.Contains(conflict.status, "complete blocked") {
		t.Fatalf("stale complete: calls=%d state=%v action=%v status=%q", updateCalls, conflict.state, conflict.conflictAction, conflict.status)
	}
	view := conflict.View().Content
	for _, want := range []string{"Remote content changed", "complete blocked", "DONE Write the note", "duration:: 60m", "complete anyway", "reload/discard", "esc: cancel"} {
		if !strings.Contains(view, want) {
			t.Fatalf("complete conflict view missing %q:\n%s", want, view)
		}
	}
	next, _ = conflict.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	after := next.(Model)
	if after.state != stateList || after.status != "" || updateCalls != 0 {
		t.Fatalf("abort stale complete: state=%v status=%q calls=%d", after.state, after.status, updateCalls)
	}
}

func TestCompleteTaskConflictOverwriteCompletesAnyway(t *testing.T) {
	var savedContent string
	data := actionTestData(func(_ context.Context, _, content string) error {
		savedContent = content
		return nil
	}, nil)
	reloaded := data
	reloaded.Tasks = nil
	m := modelForTest(context.Background(), data, func(context.Context) (Data, error) {
		return reloaded, nil
	})
	m.ops.fetchBlock = func(context.Context, Data, string) (string, bool, error) {
		return "TODO Write the note\nduration:: 60m\nnote:: external edit", true, nil
	}
	next, _ := m.Update(runeKey('c'))
	next, cmd := next.(Model).Update(runeKey('y'))
	next, _ = next.(Model).Update(cmd())
	conflict := next.(Model)
	if conflict.state != stateConflict {
		t.Fatalf("state = %v, want conflict", conflict.state)
	}
	next, cmd = conflict.Update(runeKey('o'))
	completing := next.(Model)
	if completing.state != stateSaving || completing.status != "completing…" || cmd == nil {
		t.Fatalf("overwrite launch: state=%v status=%q cmd=%v", completing.state, completing.status, cmd != nil)
	}
	msg := cmd().(taskActionMsg)
	if msg.err != nil || msg.action != actionComplete {
		t.Fatalf("overwrite complete = %#v", msg)
	}
	if savedContent != "DONE Write the note\nduration:: 60m\nnote:: external edit" {
		t.Fatalf("overwrite content = %q, want DONE applied to latest reviewed content", savedContent)
	}
	next, reloadCmd := completing.Update(msg)
	if reloadCmd == nil {
		t.Fatal("overwrite complete returned no reload command")
	}
	next, _ = next.(Model).Update(reloadCmd())
	if after := next.(Model); after.state != stateList || after.status != `Completed "Write the note".` {
		t.Fatalf("after overwrite complete: state=%v status=%q", after.state, after.status)
	}
}

func TestCompleteTaskConflictReloadFromViewKeepsView(t *testing.T) {
	updateCalls := 0
	data := actionTestData(func(context.Context, string, string) error {
		updateCalls++
		return nil
	}, nil)
	updated := actionTestData(nil, nil)
	updated.Blocks["task-1"].Content = "TODO Write the note\nduration:: 60m"
	reloadCalls := 0
	m := modelForTest(context.Background(), data, func(context.Context) (Data, error) {
		reloadCalls++
		return updated, nil
	})
	m.ops.fetchBlock = func(context.Context, Data, string) (string, bool, error) {
		return "TODO Write the note\nduration:: 60m", true, nil
	}
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	next, _ = next.(Model).Update(runeKey('c'))
	next, cmd := next.(Model).Update(runeKey('y'))
	next, _ = next.(Model).Update(cmd())
	conflict := next.(Model)
	if conflict.state != stateConflict || conflict.actionOrigin != stateView {
		t.Fatalf("conflict state=%v origin=%v", conflict.state, conflict.actionOrigin)
	}
	next, cmd = conflict.Update(runeKey('r'))
	if cmd == nil {
		t.Fatal("conflict reload returned no command")
	}
	next, _ = next.(Model).Update(cmd())
	after := next.(Model)
	if after.state != stateView || after.selectedID != "task-1" || after.status != "reloaded." {
		t.Fatalf("after conflict reload from view: state=%v selected=%q status=%q", after.state, after.selectedID, after.status)
	}
	if updateCalls != 0 || reloadCalls != 1 {
		t.Fatalf("calls update=%d reload=%d", updateCalls, reloadCalls)
	}
	if !strings.Contains(after.View().Content, "duration:: 60m") {
		t.Fatalf("view not refreshed after conflict reload:\n%s", after.View().Content)
	}
}

func TestCompleteTaskConflictMissingHidesOverwrite(t *testing.T) {
	updateCalls := 0
	data := actionTestData(func(context.Context, string, string) error {
		updateCalls++
		return nil
	}, nil)
	m := modelForTest(context.Background(), data, nil)
	m.ops.fetchBlock = func(context.Context, Data, string) (string, bool, error) {
		return "", false, nil
	}
	next, _ := m.Update(runeKey('c'))
	next, cmd := next.(Model).Update(runeKey('y'))
	next, _ = next.(Model).Update(cmd())
	conflict := next.(Model)
	if conflict.state != stateConflict || !conflict.conflictMissing {
		t.Fatalf("state=%v missing=%v, want missing conflict", conflict.state, conflict.conflictMissing)
	}
	view := conflict.View().Content
	if !strings.Contains(view, "no longer exists") || strings.Contains(view, "complete anyway") {
		t.Fatalf("missing conflict view wrong:\n%s", view)
	}
	next, cmd = conflict.Update(runeKey('o'))
	if cmd != nil || next.(Model).state != stateConflict || updateCalls != 0 {
		t.Fatalf("overwrite on missing block: cmd=%v state=%v calls=%d", cmd != nil, next.(Model).state, updateCalls)
	}
}

func TestCompleteTaskFailureKeepsTaskVisibleAndReportsError(t *testing.T) {
	data := actionTestData(func(context.Context, string, string) error {
		return errors.New("backend offline")
	}, nil)
	m := modelForTest(context.Background(), data, nil)
	m.ops.fetchBlock = func(_ context.Context, data Data, id string) (string, bool, error) {
		return data.Blocks[id].Content, true, nil
	}
	next, _ := m.Update(runeKey('c'))
	next, cmd := next.(Model).Update(runeKey('y'))
	msg := cmd().(taskActionMsg)
	next, _ = next.(Model).Update(msg)
	after := next.(Model)
	if after.state != stateList || len(after.data.Tasks) != 1 || !strings.Contains(after.status, "complete failed: backend offline") {
		t.Fatalf("complete failure: state=%v tasks=%d status=%q", after.state, len(after.data.Tasks), after.status)
	}
}

func TestDeleteTaskRequiresConfirmationAndReloads(t *testing.T) {
	deletedIDs := []string{}
	data := actionTestData(nil, func(_ context.Context, id string) error {
		deletedIDs = append(deletedIDs, id)
		return nil
	})
	reloaded := data
	reloaded.Tasks = nil
	m := modelForTest(context.Background(), data, func(context.Context) (Data, error) {
		return reloaded, nil
	})
	m.ops.fetchBlock = func(_ context.Context, data Data, id string) (string, bool, error) {
		return data.Blocks[id].Content, true, nil
	}
	next, cmd := m.Update(runeKey('d'))
	confirm := next.(Model)
	if confirm.state != stateDeleteConfirm || cmd != nil || len(deletedIDs) != 0 {
		t.Fatalf("delete start: state=%v cmd=%v deletes=%v", confirm.state, cmd != nil, deletedIDs)
	}
	view := confirm.View().Content
	for _, want := range []string{"Delete task", "Write the note", "y: delete", "esc/n: cancel"} {
		if !strings.Contains(view, want) {
			t.Fatalf("delete confirmation missing %q:\n%s", want, view)
		}
	}
	next, _ = confirm.Update(runeKey('n'))
	if next.(Model).state != stateList || len(deletedIDs) != 0 {
		t.Fatalf("cancel delete: state=%v deletes=%v", next.(Model).state, deletedIDs)
	}

	next, _ = m.Update(runeKey('d'))
	next, cmd = next.(Model).Update(runeKey('y'))
	deleting := next.(Model)
	if deleting.state != stateSaving || deleting.status != "deleting…" || cmd == nil {
		t.Fatalf("confirm delete: state=%v status=%q cmd=%v", deleting.state, deleting.status, cmd != nil)
	}
	msg := cmd().(taskActionMsg)
	if msg.err != nil || msg.action != actionDelete || msg.text != "Write the note" {
		t.Fatalf("delete result = %#v", msg)
	}
	if len(deletedIDs) != 1 || deletedIDs[0] != "task-1" {
		t.Fatalf("deleted IDs = %v", deletedIDs)
	}
	next, reloadCmd := deleting.Update(msg)
	if reloadCmd == nil {
		t.Fatal("delete success returned no reload command")
	}
	next, _ = next.(Model).Update(reloadCmd())
	after := next.(Model)
	if after.state != stateList || after.status != `Deleted "Write the note".` {
		t.Fatalf("after delete reload: state=%v status=%q", after.state, after.status)
	}
}

func TestDeleteTaskFromViewCancelKeepsViewAndStaleShowsConflict(t *testing.T) {
	deleteCalls := 0
	data := actionTestData(nil, func(context.Context, string) error {
		deleteCalls++
		return nil
	})
	m := modelForTest(context.Background(), data, nil)
	m.ops.fetchBlock = func(context.Context, Data, string) (string, bool, error) {
		return "TODO Write the note\nduration:: 60m", true, nil
	}
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	next, _ = next.(Model).Update(runeKey('d'))
	confirm := next.(Model)
	if confirm.state != stateDeleteConfirm {
		t.Fatalf("delete from view state=%v", confirm.state)
	}
	next, _ = confirm.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if next.(Model).state != stateView {
		t.Fatalf("cancel from view state=%v, want view", next.(Model).state)
	}
	next, _ = next.(Model).Update(runeKey('d'))
	next, cmd := next.(Model).Update(runeKey('y'))
	msg, ok := cmd().(actionStaleMsg)
	if !ok || msg.action != actionDelete || !strings.Contains(msg.remote, "duration:: 60m") {
		t.Fatalf("stale delete result = %#v", cmd())
	}
	next, _ = next.(Model).Update(msg)
	conflict := next.(Model)
	if deleteCalls != 0 || conflict.state != stateConflict || conflict.conflictAction != actionDelete || conflict.actionOrigin != stateView {
		t.Fatalf("stale delete: calls=%d state=%v action=%v origin=%v", deleteCalls, conflict.state, conflict.conflictAction, conflict.actionOrigin)
	}
	view := conflict.View().Content
	for _, want := range []string{"Remote content changed", "delete blocked", "duration:: 60m", "delete anyway", "reload/discard", "esc: cancel"} {
		if !strings.Contains(view, want) {
			t.Fatalf("delete conflict view missing %q:\n%s", want, view)
		}
	}
	next, _ = conflict.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if got := next.(Model); got.state != stateView || got.selectedID != "task-1" || deleteCalls != 0 {
		t.Fatalf("abort stale delete from view: state=%v selected=%q calls=%d", got.state, got.selectedID, deleteCalls)
	}
}

func TestDeleteTaskConflictOverwriteDeletesAnyway(t *testing.T) {
	deletedIDs := []string{}
	data := actionTestData(nil, func(_ context.Context, id string) error {
		deletedIDs = append(deletedIDs, id)
		return nil
	})
	reloaded := data
	reloaded.Tasks = nil
	m := modelForTest(context.Background(), data, func(context.Context) (Data, error) {
		return reloaded, nil
	})
	m.ops.fetchBlock = func(context.Context, Data, string) (string, bool, error) {
		return "TODO Write the note\nduration:: 60m", true, nil
	}
	next, _ := m.Update(runeKey('d'))
	next, cmd := next.(Model).Update(runeKey('y'))
	next, _ = next.(Model).Update(cmd())
	conflict := next.(Model)
	if conflict.state != stateConflict {
		t.Fatalf("state = %v, want conflict", conflict.state)
	}
	next, cmd = conflict.Update(runeKey('o'))
	deleting := next.(Model)
	if deleting.state != stateSaving || deleting.status != "deleting…" || cmd == nil {
		t.Fatalf("overwrite delete launch: state=%v status=%q cmd=%v", deleting.state, deleting.status, cmd != nil)
	}
	msg := cmd().(taskActionMsg)
	if msg.err != nil || msg.action != actionDelete || msg.text != "Write the note" {
		t.Fatalf("overwrite delete = %#v", msg)
	}
	if len(deletedIDs) != 1 || deletedIDs[0] != "task-1" {
		t.Fatalf("deleted IDs = %v", deletedIDs)
	}
	next, reloadCmd := deleting.Update(msg)
	if reloadCmd == nil {
		t.Fatal("overwrite delete returned no reload command")
	}
	next, _ = next.(Model).Update(reloadCmd())
	if after := next.(Model); after.state != stateList || after.status != `Deleted "Write the note".` {
		t.Fatalf("after overwrite delete: state=%v status=%q", after.state, after.status)
	}
}

func TestDeleteTaskConflictReloadFromViewKeepsView(t *testing.T) {
	deleteCalls := 0
	data := actionTestData(nil, func(context.Context, string) error {
		deleteCalls++
		return nil
	})
	updated := actionTestData(nil, nil)
	reloadCalls := 0
	m := modelForTest(context.Background(), data, func(context.Context) (Data, error) {
		reloadCalls++
		return updated, nil
	})
	m.ops.fetchBlock = func(context.Context, Data, string) (string, bool, error) {
		return "TODO Write the note\nduration:: 60m", true, nil
	}
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	next, _ = next.(Model).Update(runeKey('d'))
	next, cmd := next.(Model).Update(runeKey('y'))
	next, _ = next.(Model).Update(cmd())
	conflict := next.(Model)
	next, cmd = conflict.Update(runeKey('r'))
	if cmd == nil {
		t.Fatal("conflict reload returned no command")
	}
	next, _ = next.(Model).Update(cmd())
	after := next.(Model)
	if after.state != stateView || after.selectedID != "task-1" || after.status != "reloaded." {
		t.Fatalf("after delete conflict reload: state=%v selected=%q status=%q", after.state, after.selectedID, after.status)
	}
	if deleteCalls != 0 || reloadCalls != 1 {
		t.Fatalf("calls delete=%d reload=%d", deleteCalls, reloadCalls)
	}
}

func TestDeleteTaskMissingConflictHidesOverwrite(t *testing.T) {
	deleteCalls := 0
	data := actionTestData(nil, func(context.Context, string) error {
		deleteCalls++
		return nil
	})
	m := modelForTest(context.Background(), data, nil)
	m.ops.fetchBlock = func(context.Context, Data, string) (string, bool, error) {
		return "", false, nil
	}
	next, _ := m.Update(runeKey('d'))
	next, cmd := next.(Model).Update(runeKey('y'))
	next, _ = next.(Model).Update(cmd())
	conflict := next.(Model)
	view := conflict.View().Content
	if conflict.state != stateConflict || !conflict.conflictMissing {
		t.Fatalf("state=%v missing=%v, want missing conflict", conflict.state, conflict.conflictMissing)
	}
	if !strings.Contains(view, "no longer exists") || strings.Contains(view, "delete anyway") {
		t.Fatalf("missing delete conflict view wrong:\n%s", view)
	}
	next, cmd = conflict.Update(runeKey('o'))
	if cmd != nil || next.(Model).state != stateConflict || deleteCalls != 0 {
		t.Fatalf("overwrite on missing delete: cmd=%v state=%v calls=%d", cmd != nil, next.(Model).state, deleteCalls)
	}
}

func TestHelpAndFooterListCompleteAndDeleteKeys(t *testing.T) {
	m := modelForTest(context.Background(), listTestData(), nil)
	next, _ := m.Update(runeKey('?'))
	view := next.(Model).View().Content
	for _, want := range []string{"c: complete task", "d: delete task"} {
		if !strings.Contains(view, want) {
			t.Fatalf("list help missing %q:\n%s", want, view)
		}
	}
	m = modelForTest(context.Background(), listTestData(), nil)
	footer := strings.Split(m.View().Content, "\n")
	last := footer[len(footer)-1]
	for _, want := range []string{"enter: view", "n: new", "e: edit", "/: filter", "s: sort", "r: reload", "q: quit", "?: help"} {
		if !strings.Contains(last, want) {
			t.Fatalf("list footer missing %q: %q", want, last)
		}
	}
	if !strings.HasSuffix(last, "?: help") {
		t.Fatalf("list footer must end with help hint: %q", last)
	}
}
