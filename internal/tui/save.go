package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/termtext"
)

func (m *Model) launchEditor(req editorRequest, returnState state) tea.Cmd {
	if req.create {
		req.target = termtext.Line(req.target)
		if len(req.timeMaps) > 0 {
			maps := make([]string, len(req.timeMaps))
			for i, slug := range req.timeMaps {
				maps[i] = termtext.Line(slug)
			}
			req.timeMaps = maps
		}
	}
	m.editorBaseline = normalizeEditorText(req.content)
	m.editorReturn = returnState
	m.editorActive = true
	if !req.create && (returnState == stateList || returnState == stateView ||
		returnState == stateIssues || returnState == stateIssueDetail) {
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
	expected := loadedBlockVersion(data, id)
	return m.guardedEditSaveCmdExpecting(id, data, content, expected)
}

func (m Model) guardedEditSaveCmdExpecting(id string, data Data, content string, expected blockVersion) tea.Cmd {
	ctx := m.ctx
	return func() tea.Msg {
		current, found, err := m.fetchCurrentVersion(ctx, data, id)
		if err != nil {
			return saveFinishedMsg{id: id, content: content, err: err}
		}
		if !found || !versionEqual(current, expected) {
			return staleWriteMsg{
				id: id, content: content, loaded: expected.Content, remote: current.Content,
				found: found, loadedVersion: expected, remoteVersion: current, hasVersion: true,
			}
		}
		msg := m.ops.saveEdited(ctx, dataWithExpectedBlock(data, id, expected), id, content)()
		return m.refreshEditWriteConflict(ctx, data, id, content, expected, msg)
	}
}

func (m Model) refreshEditWriteConflict(ctx context.Context, data Data, id, content string, expected blockVersion, msg tea.Msg) tea.Msg {
	result, ok := msg.(saveFinishedMsg)
	if !ok || result.err == nil || !errors.Is(result.err, graph.ErrWriteConflict) {
		return msg
	}
	current, found, err := m.fetchCurrentVersion(ctx, data, id)
	if err != nil {
		return msg
	}
	return staleWriteMsg{
		id: id, content: content, loaded: expected.Content, remote: current.Content,
		found: found, loadedVersion: expected, remoteVersion: current, hasVersion: true,
	}
}

func (m *Model) beginOverrideEdit() (tea.Model, tea.Cmd) {
	if m.conflictMissing {
		return *m, nil
	}
	id := m.selectedID
	content := m.editedContent
	expected := m.conflictVersion()
	m.clearConflict()
	m.state = stateSaving
	m.setTransientStatus("saving…")
	ctx := m.ctx
	data := m.data
	return *m, func() tea.Msg {
		current, found, err := m.fetchCurrentVersion(ctx, data, id)
		if err != nil {
			return saveFinishedMsg{id: id, content: content, err: err}
		}
		if !found || !versionEqual(current, expected) {
			return staleWriteMsg{
				id: id, content: content, loaded: expected.Content, remote: current.Content,
				found: found, loadedVersion: expected, remoteVersion: current, hasVersion: true,
			}
		}
		msg := m.ops.saveEdited(ctx, dataWithExpectedBlock(data, id, expected), id, content)()
		return m.refreshEditWriteConflict(ctx, data, id, content, expected, msg)
	}
}

func (m *Model) clearConflict() {
	m.conflictRemote = ""
	m.conflictLoaded = ""
	m.conflictMissing = false
	m.conflictAction = actionNone
	m.conflictLoadedVersion = blockVersion{}
	m.conflictRemoteVersion = blockVersion{}
	m.conflictHasVersion = false
	m.conflictSubtreeChanged = false
}

func classifySaveError(err error, fallbackID string) (saveOutcome, string, string) {
	if err == nil {
		return saveOutcomeFailed, fallbackID, ""
	}
	if writeErr, ok := errors.AsType[*graph.WriteError](err); ok {
		id := writeErr.ID
		if id == "" {
			id = fallbackID
		}
		switch writeErr.Outcome {
		case graph.WriteOutcomePartial:
			step := writeErr.Step
			if step == "" {
				step = graph.WriteStepStatus
			}
			return saveOutcomePartial, id, step
		case graph.WriteOutcomeUnknown:
			return saveOutcomeUnknown, id, ""
		default:
			return saveOutcomeFailed, fallbackID, ""
		}
	}
	if isUncertainSaveError(err) {
		return saveOutcomeUnknown, fallbackID, ""
	}
	msg := err.Error()
	if strings.Contains(msg, "block was appended") || strings.Contains(msg, "DB Status sync failed") {
		return saveOutcomePartial, fallbackID, graph.WriteStepStatus
	}
	return saveOutcomeFailed, fallbackID, ""
}

func isUncertainSaveError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	if _, ok := errors.AsType[*url.Error](err); ok {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, marker := range []string{"lost response", "connection reset", "broken pipe", "unexpected eof", "timed out", "timeout", "deadline exceeded"} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

func (m Model) sourceForTaskID(id string) string {
	if id == "" {
		return ""
	}
	if g := m.data.GraphOf[id]; g != "" {
		return g
	}
	if t, ok := m.taskByID(id); ok && t.Graph != "" {
		return t.Graph
	}
	return ""
}

func (m Model) saveSourceContext(msg saveFinishedMsg) string {
	source := m.sourceForTaskID(msg.id)
	if m.creating {
		source = m.newSource
	}
	return m.destinationSourceLabel(source)
}

func (m Model) saveErrorIssue(msg saveFinishedMsg) resolve.Issue {
	detail := "write failed"
	if msg.err != nil {
		detail = msg.err.Error()
	}
	return resolve.Issue{Kind: "write", Context: m.saveSourceContext(msg), Detail: detail}
}

func (r *saveRecovery) title() string {
	if r == nil {
		return ""
	}
	if r.outcome == saveOutcomePartial {
		if r.created {
			return "Task created; status not synced"
		}
		return "Task updated; status not synced"
	}
	return "Save outcome unknown"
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
		if msg.outcome == saveOutcomeFailed {
			outcome, id, step := classifySaveError(msg.err, msg.id)
			msg.outcome = outcome
			if id != "" || msg.id == "" {
				msg.id = id
			}
			msg.repairStep = step
		}
		switch msg.outcome {
		case saveOutcomePartial:
			return m.handlePartialSave(msg)
		case saveOutcomeUnknown:
			return m.handleUnknownSave(msg)
		}
		m.state = stateSaveFailed
		if !m.creating {
			m.selectedID = msg.id
		}
		m.editedContent = msg.content
		m.issues = []resolve.Issue{m.saveErrorIssue(msg)}
		m.setPersistentStatus("save failed: " + msg.err.Error())
		m.viewport.SetContent(Highlight(msg.content, m.th) + "\n\n" + issuesText(m.issues, m.st))
		m.viewport.GotoTop()
		return m, nil
	}
	m.recovery = nil
	m.reloadRecovery = false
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

func (m Model) handlePartialSave(msg saveFinishedMsg) (tea.Model, tea.Cmd) {
	created := m.creating
	sourceName := m.newSource
	destination := m.destinationLabel()
	if !created {
		sourceName = m.sourceForTaskID(msg.id)
	}
	step := msg.repairStep
	if step == "" {
		step = graph.WriteStepStatus
	}
	issue := m.saveErrorIssue(msg)
	rec := &saveRecovery{
		outcome:      saveOutcomePartial,
		created:      created,
		id:           msg.id,
		step:         step,
		source:       sourceName,
		sourceLabel:  m.destinationSourceLabel(sourceName),
		destination:  destination,
		content:      msg.content,
		fallbackText: taskTitleFromContent(msg.content),
		pageCreated:  msg.pageCreated,
		err:          msg.err,
	}
	if source, ok := findSource(m.data, sourceName); ok {
		rec.client = source.Client
		_, rec.canRepair = source.Client.(graph.WriteRepairer)
	}
	if rec.id == "" {
		rec.canRepair = false
	}
	m.recovery = rec
	m.editedContent = msg.content
	m.issues = []resolve.Issue{issue}
	if created {
		m.resetNewItem()
	}
	if msg.id != "" {
		m.selectedID = msg.id
	}
	m.clearConflict()
	m.reloadAfterSave = false
	m.reloadRecovery = false
	if m.reload == nil {
		m.state = stateSavePartial
		m.viewport.SetContent(Highlight(rec.content, m.th))
		m.viewport.GotoTop()
		m.setPersistentStatus(rec.title())
		return m, nil
	}
	m.state = stateSaving
	m.reloadRecovery = true
	m.setTransientStatus(rec.title() + " — reloading…")
	return m, reloadCmd(m.ctx, m.reload)
}

func (m Model) handleUnknownSave(msg saveFinishedMsg) (tea.Model, tea.Cmd) {
	created := m.creating
	sourceName := m.newSource
	destination := m.destinationLabel()
	if !created {
		sourceName = m.sourceForTaskID(msg.id)
	}
	issue := m.saveErrorIssue(msg)
	rec := &saveRecovery{
		outcome:      saveOutcomeUnknown,
		created:      created,
		id:           msg.id,
		source:       sourceName,
		sourceLabel:  m.destinationSourceLabel(sourceName),
		destination:  destination,
		content:      msg.content,
		fallbackText: taskTitleFromContent(msg.content),
		pageCreated:  msg.pageCreated,
		err:          msg.err,
	}
	if source, ok := findSource(m.data, sourceName); ok {
		rec.client = source.Client
	}
	m.recovery = rec
	m.editedContent = msg.content
	m.issues = []resolve.Issue{issue}
	if !created && msg.id != "" {
		m.selectedID = msg.id
	}
	m.clearConflict()
	m.reloadAfterSave = false
	m.reloadRecovery = false
	m.state = stateSaveUncertain
	m.setPersistentStatus("save outcome unknown: " + msg.err.Error())
	m.viewport.SetContent(Highlight(msg.content, m.th) + "\n\n" + issuesText(m.issues, m.st))
	m.viewport.GotoTop()
	return m, nil
}

func (m Model) handleReloaded(msg reloadedMsg) (tea.Model, tea.Cmd) {
	issueEdit := !m.reloadRecovery && (m.editOrigin == stateIssues || m.editOrigin == stateIssueDetail)
	issueReload := !m.reloadRecovery && (m.reloadOrigin == stateIssues || m.reloadOrigin == stateIssueDetail)
	oldIssueIndex := m.issueSelected
	hadOldIssue := oldIssueIndex >= 0 && oldIssueIndex < len(m.data.Issues)
	var oldIssue resolve.Issue
	if hadOldIssue {
		oldIssue = m.data.Issues[oldIssueIndex]
	}
	if m.reloadRecovery {
		m.reloadRecovery = false
		rec := m.recovery
		if msg.err != nil {
			m.state = stateReloadFailed
			m.setPersistentStatus("reload failed: " + msg.err.Error())
			return m, nil
		}
		preferID := m.selectedID
		if rec != nil && rec.id != "" {
			preferID = rec.id
		} else if m.added != nil && m.added.id != "" {
			preferID = m.added.id
		}
		m.data = msg.data
		m.applyTableLayout()
		m.refreshList(preferID)
		if rec == nil {
			m.state = stateList
			return m, nil
		}
		if rec.outcome == saveOutcomePartial {
			if rec.repaired {
				m.recovery = nil
				m.pendingRevealID = ""
				m.editedContent = ""
				m.issues = nil
				m.state = stateList
				status := "Task created; status synced."
				if !rec.created {
					status = "Task updated; status synced."
				}
				m.setTransientStatus(status)
				return m, nil
			}
			m.state = stateSavePartial
			m.editedContent = rec.content
			m.viewport.SetContent(Highlight(rec.content, m.th))
			m.viewport.GotoTop()
			if rec.err != nil {
				m.issues = []resolve.Issue{{Kind: "write-partial", Context: rec.sourceLabel, Detail: rec.err.Error()}}
			} else {
				m.issues = nil
			}
			if rec.id != "" && m.listFilter != "" && m.taskExists(rec.id) && !m.taskVisible(rec.id) {
				m.pendingRevealID = rec.id
			}
			m.setPersistentStatus(rec.title())
			return m, nil
		}
		if rec.created {
			m.resetNewItem()
		}
		m.state = stateList
		m.pendingRevealID = ""
		status := "Save outcome unknown; inspect the list before creating again"
		if rec.err != nil {
			status += ": " + rec.err.Error()
		}
		m.setPersistentStatus(status)
		return m, nil
	}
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
	if issueEdit || issueReload {
		preferID = m.issuesReturnSelectedID
	} else if m.recovery != nil && m.recovery.id != "" {
		preferID = m.recovery.id
	} else if m.added != nil && m.added.id != "" {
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
		m.actionDescendants = nil
		m.actionOrigin = stateList
		m.deleteID = ""
		m.deleteText = ""
		m.deleteScope = deleteScope{}
		m.deleteSnapshot = deleteSnapshot{}
		m.conflictSubtreeChanged = false
		m.editOrigin = stateList
		m.resetNewItem()
		m.editedContent = ""
		m.issues = nil
		m.clearConflict()
		if issueEdit {
			m.selectNearestIssue(oldIssueIndex, oldIssue, hadOldIssue)
			m.issueFiltering = false
			m.state = stateIssues
			m.resizeOverlays()
			m.issuesViewport.SetHeight(max(m.issuesViewportHeight(), 1))
			m.refreshIssueList()
			m.setTransientStatus("saved.")
			return m, nil
		}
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
		return m, nil
	}
	m.editedContent = ""
	m.issues = nil
	m.clearConflict()
	m.recovery = nil
	m.setTransientStatus("reloaded.")
	if issueReload {
		m.selectNearestIssue(oldIssueIndex, oldIssue, hadOldIssue)
		m.issueFiltering = false
		origin := m.reloadOrigin
		m.reloadOrigin = stateList
		if origin == stateIssueDetail {
			if entry, _, ok := m.issueDetailEntry(); ok {
				m.state = stateIssueDetail
				m.resizeOverlays()
				m.issueDetailViewport.SetHeight(max(m.issueDetailViewportHeight(), 1))
				m.issueDetailViewport.SetContent(m.issueDetailBody(entry))
				return m, nil
			}
		}
		m.state = stateIssues
		m.resizeOverlays()
		m.issuesViewport.SetHeight(max(m.issuesViewportHeight(), 1))
		m.refreshIssueList()
		return m, nil
	}
	if m.reloadOrigin == stateView && m.taskExists(m.selectedID) {
		m.state = stateView
		m.refreshTaskView()
		return m, nil
	}
	m.state = stateList
	return m, nil
}

func (m Model) canRepairRecovery() bool {
	rec := m.recovery
	return rec != nil && rec.outcome == saveOutcomePartial && rec.id != "" &&
		rec.step != "" && rec.canRepair && rec.client != nil
}

func (m Model) reloadRecoveryState() (tea.Model, tea.Cmd) {
	if m.reload == nil {
		return m, nil
	}
	m.state = stateSaving
	m.reloadRecovery = true
	m.reloadAfterSave = false
	status := "reloading…"
	if m.recovery != nil && m.recovery.outcome == saveOutcomePartial {
		status = m.recovery.title() + " — reloading…"
	}
	m.setTransientStatus(status)
	return m, reloadCmd(m.ctx, m.reload)
}

func (m Model) startRecoveryRepair() (tea.Model, tea.Cmd) {
	if !m.canRepairRecovery() {
		return m, nil
	}
	rec := m.recovery
	m.state = stateSaving
	m.setTransientStatus("repairing " + rec.step + "…")
	ctx := m.ctx
	client := rec.client
	id := rec.id
	step := rec.step
	content := stripHintLines(rec.content)
	return m, func() tea.Msg {
		repairer, ok := client.(graph.WriteRepairer)
		if !ok {
			return repairFinishedMsg{err: errors.New("write repair is not supported by this source")}
		}
		if err := repairer.RepairWrite(ctx, id, step, content); err != nil {
			return repairFinishedMsg{err: err}
		}
		return repairFinishedMsg{}
	}
}

func (m Model) handleRepairFinished(msg repairFinishedMsg) (tea.Model, tea.Cmd) {
	rec := m.recovery
	if rec == nil {
		m.state = stateList
		return m, nil
	}
	if msg.err != nil {
		m.state = stateSavePartial
		m.viewport.SetContent(Highlight(rec.content, m.th))
		m.viewport.GotoTop()
		m.setPersistentStatus("repair failed: " + msg.err.Error())
		return m, nil
	}
	rec.repaired = true
	if m.reload == nil {
		status := "Task created; status synced."
		if !rec.created {
			status = "Task updated; status synced."
		}
		m.recovery = nil
		m.editedContent = ""
		m.issues = nil
		m.state = stateList
		m.setTransientStatus(status)
		return m, nil
	}
	m.state = stateSaving
	m.reloadRecovery = true
	m.reloadAfterSave = false
	status := "Task created; status synced — reloading…"
	if !rec.created {
		status = "Task updated; status synced — reloading…"
	}
	m.setTransientStatus(status)
	return m, reloadCmd(m.ctx, m.reload)
}

func (m *Model) dismissRecovery() (tea.Model, tea.Cmd) {
	rec := m.recovery
	m.recovery = nil
	m.reloadRecovery = false
	_, cmd := m.discardDraft()
	m.state = stateList
	if rec != nil && rec.id != "" && m.taskExists(rec.id) {
		m.selectedID = rec.id
		m.refreshList(rec.id)
	}
	return *m, cmd
}

func (m Model) handleStaleWrite(msg staleWriteMsg) (tea.Model, tea.Cmd) {
	loadedVersion := msg.loadedVersion
	remoteVersion := msg.remoteVersion
	if !msg.hasVersion {
		loadedVersion = loadedBlockVersion(m.data, msg.id)
		loadedVersion.Content = msg.loaded
		remoteVersion = loadedVersion
		remoteVersion.Content = msg.remote
	}
	m.state = stateConflict
	m.selectedID = msg.id
	m.editedContent = msg.content
	m.conflictLoaded = msg.loaded
	m.conflictRemote = msg.remote
	m.conflictMissing = !msg.found
	m.conflictAction = actionNone
	m.conflictLoadedVersion = loadedVersion
	m.conflictRemoteVersion = remoteVersion
	m.conflictHasVersion = true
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
		return editorRequest{
			content:  m.editedContent,
			create:   true,
			target:   m.destinationLabel(),
			timeMaps: TimeMapSlugs(&m.data),
			backend:  backendForSource(&m.data, m.newSource),
		}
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
