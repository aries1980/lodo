package tui

import (
	"fmt"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/resolve"
)

func (m *Model) launchEditor(req editorRequest, returnState state) tea.Cmd {
	m.editorBaseline = normalizeEditorText(req.content)
	m.editorReturn = returnState
	m.editorActive = true
	if !req.create && (returnState == stateList || returnState == stateView) {
		m.editOrigin = returnState
	}
	path, cmd := m.ops.editor(req)
	m.pendingTmp = path
	return cmd
}

func (m *Model) cleanupEditorFile(path string) {
	if path != "" {
		_ = os.Remove(path)
	}
	if m.pendingTmp == path {
		m.pendingTmp = ""
	}
}

func (m Model) quit() (tea.Model, tea.Cmd) {
	if m.cancel != nil {
		m.cancel()
	}
	if m.pendingTmp != "" {
		_ = os.Remove(m.pendingTmp)
	}
	return m, tea.Quit
}

func (m *Model) prepareSave(content string) (tea.Cmd, []resolve.Issue) {
	cmd, issues, _ := m.prepareSaveDetailed(content)
	return cmd, issues
}

func (m *Model) prepareSaveDetailed(content string) (tea.Cmd, []resolve.Issue, []string) {
	if m.creating {
		_, issues, warnings, ok := ValidateNewWithWarnings(&m.data, m.newSource, m.newPage, content)
		if !ok {
			return nil, ensureIssues(issues, "new block", "the new block failed validation"), warnings
		}
		return m.ops.saveNew(m.ctx, m.data, m.newSource, m.newPage, m.newPageNew, content), nil, warnings
	}
	_, issues, ok := ValidateEdited(&m.data, m.selectedID, content)
	if !ok {
		return nil, ensureIssues(issues, fmt.Sprintf("block %s", m.selectedID), "the edit failed validation"), nil
	}
	return m.guardedEditSaveCmd(content), nil, nil
}

func (m Model) guardedEditSaveCmd(content string) tea.Cmd {
	id := m.selectedID
	data := m.data
	loaded := m.rawContent(id)
	fetch := m.ops.fetchBlock
	save := m.ops.saveEdited
	ctx := m.ctx
	return func() tea.Msg {
		if fetch != nil {
			current, found, err := fetch(ctx, data, id)
			if err != nil {
				return saveFinishedMsg{id: id, content: content, err: err}
			}
			if !found || current != loaded {
				return staleWriteMsg{id: id, content: content, loaded: loaded, remote: current, found: found}
			}
		}
		return save(ctx, data, id, content)()
	}
}

func (m *Model) clearConflict() {
	m.conflictRemote = ""
	m.conflictLoaded = ""
	m.conflictMissing = false
	m.conflictAction = actionNone
}

func ensureIssues(issues []resolve.Issue, context, detail string) []resolve.Issue {
	if len(issues) > 0 {
		return issues
	}
	return []resolve.Issue{{Kind: resolve.IssueBadProperty, Context: context, Detail: detail}}
}

func (m *Model) submitDraft(content string) (tea.Model, tea.Cmd) {
	m.clearDestinationChange()
	m.editedContent = content
	m.clearConflict()
	cmd, issues, warnings := m.prepareSaveDetailed(content)
	if len(issues) > 0 {
		m.state = stateInvalid
		m.issues = issues
		m.duplicateWarning = ""
		m.setPersistentStatus("validation failed; save blocked")
		m.viewport.SetContent(Highlight(content, m.th) + "\n\n" + issuesText(issues, m.st))
		m.viewport.GotoTop()
		return *m, nil
	}
	if m.creating && len(warnings) > 0 {
		m.state = stateDuplicateConfirm
		m.duplicateWarning = strings.Join(warnings, "; ")
		m.issues = nil
		m.setPersistentStatus("duplicate task text; confirm to save")
		m.viewport.SetContent(Highlight(content, m.th))
		m.viewport.GotoTop()
		return *m, nil
	}
	m.duplicateWarning = ""
	m.state = stateSaving
	m.setTransientStatus("saving…")
	m.issues = nil
	return *m, cmd
}

func (m Model) handleEditorFinished(msg editorFinishedMsg) (tea.Model, tea.Cmd) {
	raw, readErr := os.ReadFile(msg.path)
	m.cleanupEditorFile(msg.path)
	baseline := m.editorBaseline
	if !m.editorActive {
		if msg.create {
			baseline = normalizeEditorText(m.newTaskTemplate())
		} else {
			baseline = normalizeEditorText(m.rawContent(msg.id))
		}
	}
	m.editorActive = false
	m.editorBaseline = ""
	changed := readErr == nil && normalizeEditorText(string(raw)) != baseline

	if readErr != nil || msg.err != nil {
		detail := ""
		if msg.err != nil {
			detail = msg.err.Error()
		} else {
			detail = readErr.Error()
		}
		m.state = stateEditorFailed
		if msg.create {
			m.creating = true
		} else {
			m.selectedID = msg.id
		}
		if changed {
			if msg.create {
				m.editedContent = cleanNewContent(string(raw))
			} else {
				m.editedContent = stripHintLines(string(raw))
			}
		} else if m.editedContent == "" && !msg.create {
			m.editedContent = strings.TrimSpace(stripHintLines(m.rawContent(msg.id)))
		} else if m.editedContent == "" && msg.create {
			m.editedContent = m.newTaskTemplate()
		}
		detailMsg := msg.err
		if detailMsg == nil {
			detailMsg = readErr
		}
		m.issues = []resolve.Issue{{Kind: "editor", Context: "editor", Detail: detail}}
		m.setPersistentStatus("editor failed: " + detailMsg.Error())
		if msg.err == nil {
			m.setPersistentStatus("cannot read temp file: " + detailMsg.Error())
			m.issues = []resolve.Issue{{Kind: "editor-read", Context: "editor", Detail: detail}}
		}
		m.viewport.SetContent(issuesText(m.issues, m.st))
		m.viewport.GotoTop()
		return m, nil
	}

	if !changed {
		switch m.editorReturn {
		case stateInvalid, stateConflict, stateDuplicateConfirm, stateEditorFailed, stateSaveFailed:
			m.state = m.editorReturn
			return m, nil
		}
		m.issues = nil
		m.clearStatus()
		if msg.create {
			origin := m.newItemOrigin
			m.resetNewItem()
			m.editedContent = ""
			m.restoreOrigin(origin)
			return m, nil
		}
		m.selectedID = msg.id
		m.editedContent = ""
		origin := m.editOrigin
		m.editOrigin = stateList
		m.restoreOrigin(origin)
		return m, nil
	}

	if msg.create {
		return m.submitDraft(cleanNewContent(string(raw)))
	}
	m.selectedID = msg.id
	m.editedContent = stripHintLines(string(raw))
	return m.submitDraft(m.editedContent)
}

func (m Model) handleSaveFinished(msg saveFinishedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.state = stateSaveFailed
		if !m.creating {
			m.selectedID = msg.id
		}
		m.editedContent = msg.content
		kind := "logseq-write"
		context := "logseq"
		if m.creating {
			kind = "write"
			context = m.newSource
		}
		m.issues = []resolve.Issue{{Kind: kind, Context: context, Detail: msg.err.Error()}}
		m.setPersistentStatus("save failed: " + msg.err.Error())
		m.viewport.SetContent(Highlight(msg.content, m.th) + "\n\n" + issuesText(m.issues, m.st))
		m.viewport.GotoTop()
		return m, nil
	}
	if m.creating {
		m.selectedID = msg.id
		m.added = &addedFeedback{
			id:           msg.id,
			destination:  m.destinationLabel(),
			fallbackText: taskTitleFromContent(msg.content),
		}
	}
	m.state = stateSaving
	m.setTransientStatus("reloading…")
	m.reloadOrigin = stateList
	m.reloadAfterSave = true
	return m, reloadCmd(m.ctx, m.reload)
}

func (m Model) handleReloaded(msg reloadedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		if m.reloadAfterSave {
			m.state = stateReloadFailed
			m.setPersistentStatus("reload failed: " + msg.err.Error())
			return m, nil
		}
		m.state = m.reloadOrigin
		if m.state == stateConflict {
			m.state = stateList
		}
		m.setPersistentStatus("reload failed: " + msg.err.Error())
		return m, nil
	}
	preferID := m.selectedID
	if m.added != nil && m.added.id != "" {
		preferID = m.added.id
	}
	m.data = msg.data
	m.applyTableLayout()
	m.refreshList(preferID)
	if m.reloadAfterSave {
		added := m.added
		action := m.reloadAction
		actionText := m.reloadActionText
		m.added = nil
		m.pendingRevealID = ""
		m.reloadAction = actionNone
		m.reloadActionText = ""
		m.actionText = ""
		m.actionContent = ""
		m.actionOrigin = stateList
		m.deleteID = ""
		m.deleteText = ""
		m.editOrigin = stateList
		m.resetNewItem()
		m.state = stateList
		m.setTransientStatus("saved.")
		if action != actionNone {
			m.setTransientStatus(fmt.Sprintf("%s %q.", action.past(), actionText))
		}
		if added != nil {
			text := added.fallbackText
			for _, t := range msg.data.Tasks {
				if t.ID == added.id {
					text = t.Text
					break
				}
			}
			status := fmt.Sprintf("Added %q to %s", text, added.destination)
			if m.listFilter != "" && m.taskExists(added.id) && !m.taskVisible(added.id) {
				m.pendingRevealID = added.id
				status += " — hidden by filter; Esc: clear filter"
			}
			m.setTransientStatus(status)
		}
		m.editedContent = ""
		m.issues = nil
		m.clearConflict()
		return m, nil
	}
	m.editedContent = ""
	m.issues = nil
	m.clearConflict()
	m.setTransientStatus("reloaded.")
	if m.reloadOrigin == stateView && m.taskExists(m.selectedID) {
		m.state = stateView
		m.refreshTaskView()
		return m, nil
	}
	m.state = stateList
	return m, nil
}

func (m Model) handleStaleWrite(msg staleWriteMsg) (tea.Model, tea.Cmd) {
	m.state = stateConflict
	m.selectedID = msg.id
	m.editedContent = msg.content
	m.conflictLoaded = msg.loaded
	m.conflictRemote = msg.remote
	m.conflictMissing = !msg.found
	m.conflictAction = actionNone
	m.issues = nil
	m.setPersistentStatus("remote content changed; save blocked")
	m.prepareConflictViewport()
	return m, nil
}

func (m *Model) discardDraft() (tea.Model, tea.Cmd) {
	m.editedContent = ""
	m.issues = nil
	m.clearStatus()
	m.clearConflict()
	if m.creating {
		origin := m.newItemOrigin
		m.resetNewItem()
		m.restoreOrigin(origin)
		return *m, nil
	}
	origin := m.editOrigin
	m.editOrigin = stateList
	m.restoreOrigin(origin)
	return *m, nil
}

func (m Model) editorRequestForDraft() editorRequest {
	if m.creating {
		return editorRequest{content: m.editedContent, create: true, target: m.destinationLabel(), timeMaps: TimeMapSlugs(&m.data)}
	}
	return editorRequest{id: m.selectedID, content: m.editedContent}
}

func (m *Model) retrySave() (tea.Model, tea.Cmd) {
	m.issues = nil
	m.state = stateSaving
	m.setTransientStatus("saving…")
	if m.creating {
		return *m, m.ops.saveNew(m.ctx, m.data, m.newSource, m.newPage, m.newPageNew, m.editedContent)
	}
	return *m, m.guardedEditSaveCmd(m.editedContent)
}
