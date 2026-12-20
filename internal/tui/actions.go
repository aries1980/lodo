package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/model"
)

type taskAction int

const (
	actionNone taskAction = iota
	actionComplete
	actionDelete
)

func (a taskAction) past() string {
	switch a {
	case actionComplete:
		return "Completed"
	case actionDelete:
		return "Deleted"
	default:
		return "Updated"
	}
}

func (a taskAction) failureStatus(err error) string {
	switch a {
	case actionComplete:
		return "complete failed: " + err.Error()
	case actionDelete:
		return "delete failed: " + err.Error()
	default:
		return "action failed: " + err.Error()
	}
}

func (a taskAction) reloadFailureTitle() string {
	switch a {
	case actionComplete:
		return "Task completed, but reload failed"
	case actionDelete:
		return "Task deleted, but reload failed"
	default:
		return "Save completed, but reload failed"
	}
}

type taskActionMsg struct {
	id     string
	action taskAction
	text   string
	err    error
}

func hasMarkerPrefix(line, marker string) bool {
	if len(line) < len(marker) || !strings.EqualFold(line[:len(marker)], marker) {
		return false
	}
	return len(line) == len(marker) || line[len(marker)] == ' ' || line[len(marker)] == '\t'
}

func completeTaskContent(content string) (string, bool) {
	if strings.TrimSpace(content) == "" {
		return "", false
	}
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || isPropLine(line) || strings.HasPrefix(trimmed, "# lodo-tui:") {
			continue
		}
		indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		body := line[len(indent):]
		for _, marker := range []string{"TODO", "DOING"} {
			if hasMarkerPrefix(body, marker) {
				lines[i] = indent + "DONE" + body[len(marker):]
				return strings.Join(lines, "\n"), true
			}
		}
		if hasMarkerPrefix(body, "DONE") || hasMarkerPrefix(body, "CANCELLED") {
			return "", false
		}
		lines[i] = indent + "DONE " + body
		return strings.Join(lines, "\n"), true
	}
	return "", false
}

func deleteBlockFromSource(ctx context.Context, data Data, id string) error {
	graphName := data.GraphOf[id]
	source, found := findSource(data, graphName)
	if !found || source.Client == nil {
		return fmt.Errorf("no task source for graph %q", graphName)
	}
	return source.Client.DeleteBlock(ctx, id)
}

func (m Model) selectedActionTask() (model.Task, bool) {
	if m.state == stateView && m.selectedID != "" {
		if t, ok := m.taskByID(m.selectedID); ok {
			return t, true
		}
	}
	if t, _, ok := m.taskAtCursor(); ok {
		return t, true
	}
	if m.selectedID != "" {
		return m.taskByID(m.selectedID)
	}
	return model.Task{}, false
}

func (m *Model) beginComplete() (tea.Model, tea.Cmd) {
	task, ok := m.selectedActionTask()
	if !ok {
		return *m, nil
	}
	loaded := m.rawContent(task.ID)
	completed, ok := completeTaskContent(loaded)
	if !ok {
		if strings.TrimSpace(loaded) == "" {
			m.setPersistentStatus("cannot complete: task has no content")
		} else {
			m.setPersistentStatus("cannot complete: task is not marked TODO or DOING")
		}
		return *m, nil
	}
	m.clearStatus()
	m.selectedID = task.ID
	m.actionOrigin = m.state
	m.actionID = task.ID
	m.actionText = task.Text
	m.state = stateSaving
	m.setTransientStatus("completing…")
	return *m, m.guardedCompleteCmd(task.ID, loaded, completed)
}

func (m *Model) startDelete() {
	task, ok := m.selectedActionTask()
	if !ok {
		return
	}
	m.selectedID = task.ID
	m.actionOrigin = m.state
	m.actionID = task.ID
	m.actionText = task.Text
	m.deleteID = task.ID
	m.deleteText = task.Text
	m.state = stateDeleteConfirm
	m.clearStatus()
}

func (m *Model) cancelDelete() (tea.Model, tea.Cmd) {
	origin := m.actionOrigin
	m.deleteID = ""
	m.deleteText = ""
	m.clearStatus()
	if origin == stateView && m.taskExists(m.selectedID) {
		m.state = stateView
		m.refreshTaskView()
		return *m, nil
	}
	m.state = stateList
	return *m, nil
}

func (m *Model) confirmDelete() (tea.Model, tea.Cmd) {
	id := m.deleteID
	if id == "" {
		return m.cancelDelete()
	}
	loaded := m.rawContent(id)
	m.state = stateSaving
	m.setTransientStatus("deleting…")
	return *m, m.guardedDeleteCmd(id, loaded)
}

func (m *Model) guardedCompleteCmd(id, loaded, completed string) tea.Cmd {
	ctx := m.ctx
	data := m.data
	fetch := m.ops.fetchBlock
	save := m.ops.saveEdited
	text := m.actionText
	return func() tea.Msg {
		if fetch != nil {
			current, found, err := fetch(ctx, data, id)
			if err != nil {
				return taskActionMsg{id: id, action: actionComplete, text: text, err: err}
			}
			if !found {
				return taskActionMsg{id: id, action: actionComplete, text: text, err: errors.New("task no longer exists; reload first")}
			}
			if current != loaded {
				return taskActionMsg{id: id, action: actionComplete, text: text, err: errors.New("task changed remotely; reload first")}
			}
		}
		if save == nil {
			return taskActionMsg{id: id, action: actionComplete, text: text, err: errors.New("save is not available")}
		}
		result := save(ctx, data, id, completed)()
		finished, ok := result.(saveFinishedMsg)
		if !ok {
			return taskActionMsg{id: id, action: actionComplete, text: text, err: fmt.Errorf("unexpected save result %T", result)}
		}
		return taskActionMsg{id: id, action: actionComplete, text: text, err: finished.err}
	}
}

func (m *Model) guardedDeleteCmd(id, loaded string) tea.Cmd {
	ctx := m.ctx
	data := m.data
	fetch := m.ops.fetchBlock
	del := m.ops.deleteBlock
	text := m.actionText
	return func() tea.Msg {
		if fetch != nil {
			current, found, err := fetch(ctx, data, id)
			if err != nil {
				return taskActionMsg{id: id, action: actionDelete, text: text, err: err}
			}
			if !found {
				return taskActionMsg{id: id, action: actionDelete, text: text, err: errors.New("task no longer exists; reload first")}
			}
			if current != loaded {
				return taskActionMsg{id: id, action: actionDelete, text: text, err: errors.New("task changed remotely; reload first")}
			}
		}
		if del == nil {
			return taskActionMsg{id: id, action: actionDelete, text: text, err: errors.New("delete is not available")}
		}
		if err := del(ctx, data, id); err != nil {
			return taskActionMsg{id: id, action: actionDelete, text: text, err: err}
		}
		return taskActionMsg{id: id, action: actionDelete, text: text}
	}
}
