package tui

import (
	tea "charm.land/bubbletea/v2"
)

func (m *Model) openHelp() {
	m.helpOpen = true
	m.helpViewport.SetContent(m.helpBody())
	m.helpViewport.GotoTop()
}

func (m Model) updateKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	m.resizeOverlays()
	m.syncViewportHeight()
	key := msg.String()
	if m.helpOpen {
		if key == "ctrl+c" {
			return m.quit()
		}
		switch key {
		case "?", "esc":
			m.helpOpen = false
			return m, nil
		case "up", "down", "j", "k", "pgup", "pgdown":
			var cmd tea.Cmd
			m.helpViewport, cmd = m.helpViewport.Update(msg)
			return m, cmd
		case "home", "g":
			m.helpViewport.GotoTop()
			return m, nil
		case "end", "G":
			m.helpViewport.GotoBottom()
			return m, nil
		}
		m.helpOpen = false
		return m, nil
	}
	if key == "?" && !m.literalPickerInput() && (m.state != stateList || !m.filtering) && (m.state != stateIssues || !m.issueFiltering) {
		m.openHelp()
		return m, nil
	}
	switch m.state {
	case stateList:
		if m.filtering {
			return m.updateListFilterKey(msg, key)
		}
		switch key {
		case "ctrl+c", "q":
			return m.quit()
		case "r":
			m.selectedID = m.currentTaskID()
			m.reloadOrigin = stateList
			m.reloadAfterSave = false
			m.state = stateSaving
			m.setTransientStatus("reloading…")
			return m, reloadCmd(m.ctx, m.reload)
		case "/":
			m.filtering = true
			m.clearStatus()
			return m, nil
		case "i":
			m.openIssues()
			return m, nil
		case "s":
			id := m.currentTaskID()
			m.sortMode = m.sortMode.next()
			m.refreshList(id)
			m.clearStatus()
			return m, nil
		case "esc":
			if m.listFilter != "" {
				m.clearListFilter()
				return m, nil
			}
			if m.status != "" {
				m.clearStatus()
				m.recovery = nil
				m.editedContent = ""
				m.issues = nil
			}
			return m, nil
		case "enter":
			_, id, ok := m.taskAtCursor()
			if !ok {
				return m, nil
			}
			m.selectedID = id
			m.propertiesExpanded = false
			m.state = stateView
			m.refreshTaskView()
			m.viewport.GotoTop()
			return m, nil
		case "e":
			_, id, ok := m.taskAtCursor()
			if !ok {
				return m, nil
			}
			m.selectedID = id
			return m, m.launchEditor(editorRequest{id: id, content: m.rawContent(id)}, stateList)
		case "c":
			return m.beginComplete()
		case "d":
			m.startDelete()
			return m, nil
		case "n":
			m.startNewItem()
			return m, nil
		default:
			var cmd tea.Cmd
			m.table, cmd = m.table.Update(msg)
			return m, cmd
		}
	case stateIssues:
		if m.issueFiltering {
			return m.updateIssueFilterKey(msg, key)
		}
		switch key {
		case "ctrl+c":
			return m.quit()
		case "/":
			if len(m.data.Issues) == 0 {
				return m, nil
			}
			m.issueFiltering = true
			m.clearStatus()
			return m, nil
		case "enter":
			entries := m.visibleIssueEntries()
			if len(entries) == 0 {
				return m, nil
			}
			idx := issueVisibleIndex(entries, m.issueSelected)
			if idx < 0 {
				idx = 0
			}
			m.openIssueDetail(entries[idx])
			return m, nil
		case "e":
			entries := m.visibleIssueEntries()
			entry, ok := issueEntrySelected(entries, m.issueSelected)
			if !ok || !entry.CanEdit {
				return m, nil
			}
			return m, m.launchIssueEditor(entry)
		case "esc":
			if m.issueFilter != "" && len(m.visibleIssueEntries()) == 0 {
				m.clearIssueFilter()
				return m, nil
			}
			m.closeIssues()
			return m, nil
		case "q":
			m.closeIssues()
			return m, nil
		case "up", "k":
			m.moveIssueSelection(-1)
			return m, nil
		case "down", "j":
			m.moveIssueSelection(1)
			return m, nil
		case "pgup":
			m.moveIssueSelection(-m.issuePageStep())
			return m, nil
		case "pgdown":
			m.moveIssueSelection(m.issuePageStep())
			return m, nil
		case "home", "g":
			m.selectIssueEdge(false)
			return m, nil
		case "end", "G":
			m.selectIssueEdge(true)
			return m, nil
		}
		return m, nil
	case stateIssueDetail:
		switch key {
		case "ctrl+c":
			return m.quit()
		case "esc", "q":
			m.closeIssueDetail()
			return m, nil
		case "e":
			entry, _, ok := m.issueDetailEntry()
			if !ok || !entry.CanEdit {
				return m, nil
			}
			return m, m.launchIssueEditor(entry)
		case "home", "g":
			m.issueDetailViewport.GotoTop()
			return m, nil
		case "end", "G":
			m.issueDetailViewport.GotoBottom()
			return m, nil
		case "up", "down", "j", "k", "pgup", "pgdown":
			var cmd tea.Cmd
			m.issueDetailViewport, cmd = m.issueDetailViewport.Update(msg)
			return m, cmd
		}
		return m, nil
	case stateView:
		switch key {
		case "esc", "q":
			m.clearStatus()
			m.state = stateList
			return m, nil
		case "tab":
			m.propertiesExpanded = !m.propertiesExpanded
			m.refreshTaskView()
			m.viewport.GotoTop()
			return m, nil
		case "home", "g":
			m.viewport.GotoTop()
			return m, nil
		case "end", "G":
			m.viewport.GotoBottom()
			return m, nil
		case "e":
			return m, m.launchEditor(editorRequest{id: m.selectedID, content: m.rawContent(m.selectedID)}, stateView)
		case "c":
			return m.beginComplete()
		case "d":
			m.startDelete()
			return m, nil
		case "r":
			m.reloadOrigin = stateView
			m.reloadAfterSave = false
			m.state = stateSaving
			m.setTransientStatus("reloading…")
			return m, reloadCmd(m.ctx, m.reload)
		case "n":
			m.startNewItem()
			return m, nil
		case "ctrl+c":
			return m.quit()
		default:
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			return m, cmd
		}
	case stateInvalid:
		switch key {
		case "esc":
			return m.discardDraft()
		case "e":
			return m, m.launchEditor(m.editorRequestForDraft(), stateInvalid)
		case "t":
			if !m.canFixTimeMap() {
				return m, nil
			}
			slugs := TimeMapSlugs(&m.data)
			options := append([]string{"(default — clear time-map::)"}, slugs...)
			values := append([]string{""}, slugs...)
			m.picker.set("Select time-map", options, values, 0, pickerApplyFooter)
			m.state = stateFixMap
			return m, nil
		case "d":
			if m.creating {
				m.startDestinationChange()
				return m, nil
			}
			return m, nil
		case "ctrl+c", "q":
			return m.quit()
		default:
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			return m, cmd
		}
	case stateDuplicateConfirm:
		switch key {
		case "esc":
			return m.discardDraft()
		case "e":
			return m, m.launchEditor(m.editorRequestForDraft(), stateDuplicateConfirm)
		case "d":
			m.startDestinationChange()
			return m, nil
		case "y", "Y":
			if !m.confirmationFits() {
				m.setPersistentStatus(confirmationResizeStatus)
				return m, nil
			}
			m.duplicateWarning = ""
			m.issues = nil
			m.state = stateSaving
			m.setTransientStatus("saving…")
			return m, m.ops.saveNew(m.ctx, m.data, m.newSource, m.newPage, m.newPageNew, m.editedContent)
		case "ctrl+c", "q":
			return m.quit()
		default:
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			return m, cmd
		}
	case stateCompleteConfirm:
		switch key {
		case "y", "Y":
			if !m.confirmationFits() {
				m.setPersistentStatus(confirmationResizeStatus)
				return m, nil
			}
			return m.confirmComplete()
		case "esc", "n", "N":
			return m.cancelAction()
		case "ctrl+c", "q":
			return m.quit()
		}
		return m, nil
	case stateDeleteConfirm:
		switch key {
		case "y", "Y":
			if !m.confirmationFits() {
				m.setPersistentStatus(confirmationResizeStatus)
				return m, nil
			}
			return m.confirmDelete()
		case "esc", "n", "N":
			return m.cancelDelete()
		case "ctrl+c", "q":
			return m.quit()
		}
		return m, nil
	case stateConflict:
		m.syncConflictViewport()
		switch key {
		case "esc":
			if m.conflictAction == actionNone {
				return m.discardDraft()
			}
			return m.cancelAction()
		case "e":
			if m.conflictAction == actionNone {
				return m, m.launchEditor(m.editorRequestForDraft(), stateConflict)
			}
			return m, nil
		case "o":
			if !m.conflictOverwriteAllowed() {
				return m, nil
			}
			if m.conflictAction == actionNone {
				return m.beginOverrideEdit()
			}
			return m.overwriteActionConflict()
		case "r":
			if m.conflictAction == actionNone {
				origin := m.editOrigin
				m.editOrigin = stateList
				m.clearConflict()
				m.editedContent = ""
				m.issues = nil
				m.reloadOrigin = origin
				m.reloadAfterSave = false
				m.state = stateSaving
				m.setTransientStatus("reloading…")
				return m, reloadCmd(m.ctx, m.reload)
			}
			return m.reloadActionConflict()
		case "ctrl+c", "q":
			return m.quit()
		default:
			var cmd tea.Cmd
			m.conflictViewport, cmd = m.conflictViewport.Update(msg)
			return m, cmd
		}
	case stateEditorFailed:
		switch key {
		case "esc":
			return m.discardDraft()
		case "e":
			return m, m.launchEditor(m.editorRequestForDraft(), stateEditorFailed)
		case "ctrl+c", "q":
			return m.quit()
		default:
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			return m, cmd
		}
	case stateSaveFailed:
		switch key {
		case "esc":
			return m.discardDraft()
		case "e":
			return m, m.launchEditor(m.editorRequestForDraft(), stateSaveFailed)
		case "s", "ctrl+s":
			return m.retrySave()
		case "ctrl+c", "q":
			return m.quit()
		default:
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			return m, cmd
		}
	case stateSavePartial:
		switch key {
		case "esc":
			return m.dismissRecovery()
		case "r":
			return m.reloadRecoveryState()
		case "s", "ctrl+s":
			if !m.canRepairRecovery() {
				return m, nil
			}
			return m.startRecoveryRepair()
		case "ctrl+c", "q":
			return m.quit()
		default:
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			return m, cmd
		}
	case stateSaveUncertain:
		switch key {
		case "esc":
			return m.dismissRecovery()
		case "r":
			return m.reloadRecoveryState()
		case "ctrl+c", "q":
			return m.quit()
		default:
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			return m, cmd
		}
	case stateFixMap:
		return m.updatePickerKey(msg)
	case statePickSource, statePickPage:
		return m.updatePickerKey(msg)
	case stateSaving:
		if key == "ctrl+c" {
			return m.quit()
		}
		return m, nil
	case stateReloadFailed:
		switch key {
		case "r":
			if m.recovery != nil {
				return m.reloadRecoveryState()
			}
			m.reloadOrigin = stateReloadFailed
			m.reloadAfterSave = true
			m.state = stateSaving
			m.setTransientStatus("reloading…")
			return m, reloadCmd(m.ctx, m.reload)
		case "esc":
			if m.recovery != nil {
				return m.dismissRecovery()
			}
			return m, nil
		case "ctrl+c", "q":
			return m.quit()
		}
		return m, nil
	}
	return m, nil
}

func (m Model) updateListFilterKey(msg tea.KeyPressMsg, key string) (tea.Model, tea.Cmd) {
	switch key {
	case "ctrl+c":
		return m.quit()
	case "esc":
		m.filtering = false
		m.clearListFilter()
		return m, nil
	case "enter":
		m.filtering = false
		return m, nil
	case "backspace":
		m.backspaceListFilter()
		return m, nil
	case "ctrl+u":
		m.clearListFilter()
		return m, nil
	case "space":
		m.appendListFilter(" ")
		return m, nil
	}
	if msg.Text != "" && msg.Mod&(tea.ModCtrl|tea.ModAlt) == 0 {
		m.appendListFilter(msg.Text)
	}
	return m, nil
}

func (m Model) inPicker() bool {
	return m.state == stateFixMap || m.state == statePickSource || m.state == statePickPage
}

func (m Model) literalPickerInput() bool {
	return m.inPicker() && m.picker.literal
}

func (m Model) updatePickerKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	page := m.pickerWindowSize()
	if page < 1 {
		page = 1
	}
	if key == "/" && !m.picker.literal {
		m.picker.literal = true
		return m, nil
	}
	switch key {
	case "ctrl+c":
		return m.quit()
	case "esc":
		if m.picker.literal || m.picker.query != "" {
			m.picker.literal = false
			m.picker.clearQuery()
			return m, nil
		}
		if m.changingDestination {
			if m.state == statePickPage && len(writableTaskSources(m.data)) > 1 {
				m.showSourcePicker(m.pendingSource)
				return m, nil
			}
			m.cancelDestinationChange()
			return m, nil
		}
		switch m.state {
		case stateFixMap:
			m.state = stateInvalid
		case statePickPage:
			if len(writableTaskSources(m.data)) > 1 {
				m.showSourcePicker(m.newSource)
				return m, nil
			}
			return m.cancelNewItemFlow()
		default:
			return m.cancelNewItemFlow()
		}
		return m, nil
	case "ctrl+u":
		m.picker.clearQuery()
		return m, nil
	case "up":
		m.picker.moveUp()
		return m, nil
	case "down":
		m.picker.moveDown()
		return m, nil
	case "pgup":
		m.picker.moveBy(-page)
		return m, nil
	case "pgdown":
		m.picker.moveBy(page)
		return m, nil
	case "home":
		m.picker.gotoTop()
		return m, nil
	case "end":
		m.picker.gotoBottom()
		return m, nil
	case "backspace":
		m.picker.backspaceQuery()
		return m, nil
	case "space":
		if m.picker.query == "" && !m.picker.literal {
			return m, nil
		}
		m.picker.appendQuery(" ")
		return m, nil
	case "enter":
		val, ok := m.picker.selectedValue()
		if !ok {
			return m, nil
		}
		switch m.state {
		case statePickSource:
			m.chooseSource(val)
			return m, nil
		case statePickPage:
			page := val
			isNew := false
			if val == newPageMarker {
				page = m.picker.newPageName()
				isNew = true
			}
			if m.changingDestination {
				m.newSource = m.pendingSource
				m.newPage = page
				m.newPageNew = isNew
				m.lastSource = m.newSource
				m.lastPage = page
				return m.submitDraft(m.editedContent)
			}
			return m, m.startNewEditor(page, isNew)
		case stateFixMap:
			patched := PatchTimeMap(m.editedContent, val, val == "")
			return m.submitDraft(patched)
		}
		return m, nil
	}
	if !m.picker.literal && m.picker.query == "" {
		switch key {
		case "q":
			return m.quit()
		case "j":
			m.picker.moveDown()
			return m, nil
		case "k":
			m.picker.moveUp()
			return m, nil
		case "g":
			m.picker.gotoTop()
			return m, nil
		case "G":
			m.picker.gotoBottom()
			return m, nil
		}
	}
	if msg.Text != "" && msg.Mod&(tea.ModCtrl|tea.ModAlt) == 0 {
		m.picker.appendQuery(msg.Text)
	}
	return m, nil
}
