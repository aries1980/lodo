package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/graph"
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

func (a taskAction) conflictStatus() string {
	switch a {
	case actionComplete:
		return "remote content changed; complete blocked"
	case actionDelete:
		return "remote content changed; delete blocked"
	default:
		return "remote content changed; save blocked"
	}
}

type taskActionMsg struct {
	id     string
	action taskAction
	text   string
	err    error
}

type actionStaleMsg struct {
	id            string
	action        taskAction
	text          string
	loaded        string
	remote        string
	found         bool
	completed     string
	loadedVersion blockVersion
	remoteVersion blockVersion
	hasVersion    bool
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

func completionFromVersion(v blockVersion, found bool) (string, bool) {
	if !found {
		return "", false
	}
	marker := strings.ToUpper(strings.TrimSpace(v.Marker))
	if marker == string(model.MarkerDONE) || marker == string(model.MarkerCANCELLED) {
		return "", false
	}
	return completeTaskContent(v.Content)
}

func pendingDescendantTitles(data Data, id string) []string {
	if id == "" {
		return nil
	}
	var target *graph.Block
	if input, ok := data.Inputs[data.GraphOf[id]]; ok {
		target = findBlock(input.Trees, id)
	}
	if target == nil {
		target = data.Blocks[id]
	}
	if target == nil {
		return nil
	}
	var titles []string
	seen := map[*graph.Block]bool{}
	var walk func([]*graph.Block)
	walk = func(blocks []*graph.Block) {
		for _, block := range blocks {
			if block == nil || seen[block] {
				continue
			}
			seen[block] = true
			marker := strings.ToUpper(strings.TrimSpace(canonicalMarker(block)))
			if marker == string(model.MarkerDONE) || marker == string(model.MarkerCANCELLED) {
				continue
			}
			if marker == string(model.MarkerTODO) || marker == string(model.MarkerDOING) {
				title := taskTitleFromContent(block.Content)
				if title == "" {
					title = block.UUID
				}
				if title == "" {
					title = "untitled"
				}
				titles = append(titles, title)
			}
			walk(block.Children)
		}
	}
	walk(target.Children)
	return titles
}

func deleteBlockFromSource(ctx context.Context, data Data, id string) error {
	graphName := data.GraphOf[id]
	source, found := findSource(data, graphName)
	if !found || source.Client == nil {
		return fmt.Errorf("no task source for graph %q", graphName)
	}
	if conditional, ok := source.Client.(graph.ConditionalWriter); ok && data.Blocks[id] != nil {
		return conditional.DeleteBlockIfUnchanged(ctx, id, data.Blocks[id].Content)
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
	m.actionText = task.Text
	m.actionContent = completed
	m.actionDescendants = pendingDescendantTitles(m.data, task.ID)
	m.state = stateCompleteConfirm
	return *m, nil
}

func (m *Model) confirmComplete() (tea.Model, tea.Cmd) {
	id := m.selectedID
	if id == "" {
		return m.cancelAction()
	}
	loaded := m.rawContent(id)
	completed := m.actionContent
	if completed == "" {
		var ok bool
		completed, ok = completeTaskContent(loaded)
		if !ok {
			return m.cancelAction()
		}
	}
	m.state = stateSaving
	m.setTransientStatus("completing…")
	return *m, m.guardedCompleteCmd(id, loaded, completed)
}

func (m *Model) startDelete() {
	task, ok := m.selectedActionTask()
	if !ok {
		return
	}
	m.selectedID = task.ID
	m.actionOrigin = m.state
	m.actionText = task.Text
	m.deleteID = task.ID
	m.deleteText = task.Text
	m.actionContent = ""
	m.actionDescendants = nil
	m.state = stateDeleteConfirm
	m.clearStatus()
}

func (m *Model) cancelDelete() (tea.Model, tea.Cmd) {
	return m.cancelAction()
}

func (m *Model) cancelAction() (tea.Model, tea.Cmd) {
	origin := m.actionOrigin
	m.clearConflict()
	m.actionOrigin = stateList
	m.actionText = ""
	m.actionContent = ""
	m.actionDescendants = nil
	m.deleteID = ""
	m.deleteText = ""
	m.clearStatus()
	m.restoreOrigin(origin)
	return *m, nil
}

func (m *Model) confirmDelete() (tea.Model, tea.Cmd) {
	id := m.deleteID
	if id == "" {
		return m.cancelDelete()
	}
	loaded := m.rawContent(id)
	m.selectedID = id
	m.state = stateSaving
	m.setTransientStatus("deleting…")
	return *m, m.guardedDeleteCmd(id, loaded)
}

func completeTaskCmd(ctx context.Context, data Data, ops ioOps, id, completed, text string) tea.Cmd {
	save := ops.saveEdited
	return func() tea.Msg {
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

func deleteTaskCmd(ctx context.Context, data Data, ops ioOps, id, text string) tea.Cmd {
	del := ops.deleteBlock
	return func() tea.Msg {
		if del == nil {
			return taskActionMsg{id: id, action: actionDelete, text: text, err: errors.New("delete is not available")}
		}
		if err := del(ctx, data, id); err != nil {
			return taskActionMsg{id: id, action: actionDelete, text: text, err: err}
		}
		return taskActionMsg{id: id, action: actionDelete, text: text}
	}
}

func (m *Model) guardedCompleteCmd(id, loaded, completed string) tea.Cmd {
	ctx := m.ctx
	data := m.data
	ops := m.ops
	text := m.actionText
	expected := loadedBlockVersion(data, id)
	expected.Content = loaded
	return func() tea.Msg {
		current, found, err := m.fetchCurrentVersion(ctx, data, id)
		if err != nil {
			return taskActionMsg{id: id, action: actionComplete, text: text, err: err}
		}
		if !found || !versionEqual(current, expected) {
			latest, _ := completionFromVersion(current, found)
			return actionStaleMsg{
				id: id, action: actionComplete, text: text, loaded: expected.Content,
				remote: current.Content, found: found, completed: latest,
				loadedVersion: expected, remoteVersion: current, hasVersion: true,
			}
		}
		msg := completeTaskCmd(ctx, dataWithExpectedBlock(data, id, expected), ops, id, completed, text)()
		return m.refreshActionWriteConflict(ctx, data, id, actionComplete, text, completed, expected, msg)
	}
}

func (m *Model) guardedDeleteCmd(id, loaded string) tea.Cmd {
	ctx := m.ctx
	data := m.data
	ops := m.ops
	text := m.actionText
	expected := loadedBlockVersion(data, id)
	expected.Content = loaded
	return func() tea.Msg {
		current, found, err := m.fetchCurrentVersion(ctx, data, id)
		if err != nil {
			return taskActionMsg{id: id, action: actionDelete, text: text, err: err}
		}
		if !found || !versionEqual(current, expected) {
			return actionStaleMsg{
				id: id, action: actionDelete, text: text, loaded: expected.Content,
				remote: current.Content, found: found,
				loadedVersion: expected, remoteVersion: current, hasVersion: true,
			}
		}
		msg := deleteTaskCmd(ctx, dataWithExpectedBlock(data, id, expected), ops, id, text)()
		return m.refreshActionWriteConflict(ctx, data, id, actionDelete, text, "", expected, msg)
	}
}

func (m *Model) refreshActionWriteConflict(ctx context.Context, data Data, id string, action taskAction, text, completed string, expected blockVersion, msg tea.Msg) tea.Msg {
	result, ok := msg.(taskActionMsg)
	if !ok || result.err == nil || !errors.Is(result.err, graph.ErrWriteConflict) {
		return msg
	}
	current, found, err := m.fetchCurrentVersion(ctx, data, id)
	if err != nil {
		return msg
	}
	completedForConflict := completed
	if action == actionComplete {
		completedForConflict, _ = completionFromVersion(current, found)
	}
	return actionStaleMsg{
		id: id, action: action, text: text, loaded: expected.Content,
		remote: current.Content, found: found, completed: completedForConflict,
		loadedVersion: expected, remoteVersion: current, hasVersion: true,
	}
}

func (m *Model) overrideActionCmd(action taskAction, id, text, completed string, expected blockVersion) tea.Cmd {
	ctx := m.ctx
	data := m.data
	ops := m.ops
	return func() tea.Msg {
		current, found, err := m.fetchCurrentVersion(ctx, data, id)
		if err != nil {
			return taskActionMsg{id: id, action: action, text: text, err: err}
		}
		if !found || !versionEqual(current, expected) {
			completedForConflict := completed
			if action == actionComplete {
				completedForConflict, _ = completionFromVersion(current, found)
			}
			return actionStaleMsg{
				id: id, action: action, text: text, loaded: expected.Content,
				remote: current.Content, found: found, completed: completedForConflict,
				loadedVersion: expected, remoteVersion: current, hasVersion: true,
			}
		}
		writeData := dataWithExpectedBlock(data, id, expected)
		var msg tea.Msg
		switch action {
		case actionComplete:
			latest, ok := completionFromVersion(expected, true)
			if !ok {
				return taskActionMsg{id: id, action: action, text: text, err: errors.New("task is not marked TODO or DOING")}
			}
			msg = completeTaskCmd(ctx, writeData, ops, id, latest, text)()
		case actionDelete:
			msg = deleteTaskCmd(ctx, writeData, ops, id, text)()
		default:
			return taskActionMsg{id: id, action: action, text: text, err: fmt.Errorf("unsupported action %d", action)}
		}
		return m.refreshActionWriteConflict(ctx, data, id, action, text, completed, expected, msg)
	}
}

func (m Model) conflictOverwriteAllowed() bool {
	if m.conflictMissing {
		return false
	}
	if m.conflictAction == actionComplete {
		_, ok := completionFromVersion(m.conflictVersion(), true)
		return ok
	}
	return true
}

func (m *Model) overwriteActionConflict() (tea.Model, tea.Cmd) {
	action := m.conflictAction
	if action == actionNone || !m.conflictOverwriteAllowed() {
		return *m, nil
	}
	id := m.selectedID
	text := m.actionText
	completed := m.actionContent
	expected := m.conflictVersion()
	if action == actionComplete {
		latest, ok := completionFromVersion(expected, true)
		if !ok {
			return *m, nil
		}
		completed = latest
	}
	m.clearConflict()
	m.state = stateSaving
	switch action {
	case actionComplete:
		m.setTransientStatus("completing…")
	case actionDelete:
		m.setTransientStatus("deleting…")
	default:
		m.state = stateConflict
		return *m, nil
	}
	return *m, m.overrideActionCmd(action, id, text, completed, expected)
}

func (m *Model) reloadActionConflict() (tea.Model, tea.Cmd) {
	origin := m.actionOrigin
	m.clearConflict()
	m.editedContent = ""
	m.issues = nil
	m.actionOrigin = stateList
	m.actionText = ""
	m.actionContent = ""
	m.actionDescendants = nil
	m.deleteID = ""
	m.deleteText = ""
	m.reloadOrigin = origin
	m.reloadAfterSave = false
	m.state = stateSaving
	m.setTransientStatus("reloading…")
	return *m, reloadCmd(m.ctx, m.reload)
}

func (m Model) handleTaskAction(msg taskActionMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		origin := m.actionOrigin
		m.clearConflict()
		m.actionOrigin = stateList
		m.actionText = ""
		m.actionContent = ""
		m.actionDescendants = nil
		m.deleteID = ""
		m.deleteText = ""
		m.restoreOrigin(origin)
		m.setPersistentStatus(msg.action.failureStatus(msg.err))
		return m, nil
	}
	m.reloadOrigin = stateList
	m.reloadAfterSave = true
	m.reloadAction = msg.action
	m.reloadActionText = msg.text
	m.actionOrigin = stateList
	m.actionText = ""
	m.actionContent = ""
	m.actionDescendants = nil
	m.deleteID = ""
	m.deleteText = ""
	m.state = stateSaving
	m.setTransientStatus("reloading…")
	return m, reloadCmd(m.ctx, m.reload)
}

func (m Model) handleActionStale(msg actionStaleMsg) (tea.Model, tea.Cmd) {
	m.state = stateConflict
	m.selectedID = msg.id
	m.actionText = msg.text
	m.actionContent = msg.completed
	if msg.action == actionComplete {
		if msg.hasVersion {
			if latest, ok := completionFromVersion(msg.remoteVersion, msg.found); ok {
				m.actionContent = latest
			} else {
				m.actionContent = ""
			}
		} else if latest, ok := completionFromVersion(blockVersion{Content: msg.remote}, msg.found); ok {
			m.actionContent = latest
		} else {
			m.actionContent = ""
		}
		m.actionDescendants = pendingDescendantTitles(m.data, msg.id)
	}
	m.conflictLoaded = msg.loaded
	m.conflictRemote = msg.remote
	loadedVersion := msg.loadedVersion
	remoteVersion := msg.remoteVersion
	if !msg.hasVersion {
		loadedVersion = loadedBlockVersion(m.data, msg.id)
		loadedVersion.Content = msg.loaded
		remoteVersion = loadedVersion
		remoteVersion.Content = msg.remote
	}
	m.conflictLoadedVersion = loadedVersion
	m.conflictRemoteVersion = remoteVersion
	m.conflictHasVersion = true
	m.conflictMissing = !msg.found
	m.conflictAction = msg.action
	m.editedContent = ""
	m.issues = nil
	m.setPersistentStatus(msg.action.conflictStatus())
	m.prepareConflictViewport()
	return m, nil
}
