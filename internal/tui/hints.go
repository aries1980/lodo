package tui

type hintAction struct {
	key        string
	footerDesc string
	helpDesc   string
	inFooter   bool
}

func footerAction(key, desc, help string) hintAction {
	if help == "" {
		help = desc
	}
	return hintAction{key: key, footerDesc: desc, helpDesc: help, inFooter: true}
}

func helpAction(key, help string) hintAction {
	return hintAction{key: key, helpDesc: help}
}

func (a hintAction) footerSegment() string {
	if a.footerDesc == "" {
		return ""
	}
	return a.key + ": " + a.footerDesc
}

func (a hintAction) helpLine() string {
	desc := a.helpDesc
	if desc == "" {
		desc = a.footerDesc
	}
	if desc == "" {
		return ""
	}
	return a.key + ": " + desc
}

func (m Model) stateActions() []hintAction {
	switch m.state {
	case stateList:
		if m.filtering {
			return []hintAction{
				footerAction("enter", "apply", "apply filter"),
				footerAction("esc", "clear", "clear filter"),
				footerAction("ctrl+u", "reset", "reset filter"),
			}
		}
		hasVisible := len(m.visibleTasks()) > 0
		actions := make([]hintAction, 0, 16)
		if hasVisible {
			actions = append(actions, footerAction("enter", "view", "view selected task"))
		}
		if hasVisible || len(writableTaskSources(m.data)) > 0 {
			actions = append(actions, footerAction("n", "new", "new task"))
		}
		actions = append(actions, footerAction("/", "filter", "filter (esc clears), Enter apply, Ctrl+U reset"))
		if hasVisible {
			actions = append(actions, footerAction("e", "edit", "edit in $EDITOR"))
		}
		actions = append(actions,
			footerAction("s", "sort", "cycle sort mode"),
			footerAction("r", "reload", "reload"),
		)
		if len(m.data.Issues) > 0 {
			actions = append(actions, footerAction("i", "issues", "view loaded graph issues"))
		}
		if m.listFilter != "" {
			actions = append(actions, footerAction("esc", "clear filter", "clear filter"))
		}
		actions = append(actions, footerAction("q", "quit", "quit"))
		if hasVisible {
			actions = append(actions,
				footerAction("c", "complete", "complete task"),
				footerAction("d", "delete", "delete task"),
				helpAction("up/down/j/k", "move"),
				helpAction("home/end/g/G", "first/last"),
				helpAction("pgup/pgdn", "page"),
			)
		}
		return append(actions, footerAction("?", "help", "help"))
	case stateIssues:
		if m.issueFiltering {
			return m.issueFilterActions()
		}
		if len(m.data.Issues) == 0 {
			return []hintAction{
				footerAction("esc/q", "back to list", "back to list"),
				footerAction("?", "help", "help"),
			}
		}
		entries := m.visibleIssueEntries()
		hasVisible := len(entries) > 0
		actions := make([]hintAction, 0, 12)
		if hasVisible {
			actions = append(actions,
				footerAction("enter", "details", "open issue details"),
			)
			if entry, ok := issueEntrySelected(entries, m.issueSelected); ok && entry.CanEdit {
				actions = append(actions, footerAction("e", "edit", "edit the issue's referring block in $EDITOR"))
			}
			actions = append(actions, footerAction("/", "filter", "filter issues (esc clears), Enter apply, Ctrl+U reset"))
		}
		if hasVisible {
			actions = append(actions, footerAction("esc/q", "back to list", "back to list"))
			actions = append(actions,
				helpAction("up/down/j/k", "move"),
				helpAction("home/end/g/G", "first/last"),
				helpAction("pgup/pgdn", "page"),
			)
		} else {
			actions = append(actions,
				footerAction("esc", "clear filter", "clear filter"),
				footerAction("q", "back to list", "back to list"),
			)
		}
		return append(actions, footerAction("?", "help", "help"))
	case stateIssueDetail:
		actions := make([]hintAction, 0, 7)
		if entry, _, ok := m.issueDetailEntry(); ok && entry.CanEdit {
			actions = append(actions, footerAction("e", "edit", "edit the issue's referring block in $EDITOR"))
		}
		actions = append(actions,
			footerAction("esc/q", "back to issues", "back to issues"),
			helpAction("up/down/j/k", "scroll"),
			helpAction("pgup/pgdn", "page"),
			helpAction("home/end/g/G", "first/last"),
			footerAction("?", "help", "help"),
		)
		return actions
	case stateView:
		tabDesc, tabHelp := "properties", "show expanded properties"
		if m.propertiesExpanded {
			tabDesc, tabHelp = "block content", "show block content"
		}
		return []hintAction{
			footerAction("esc/q", "back to list", "back to list"),
			footerAction("tab", tabDesc, tabHelp),
			footerAction("e", "edit", "edit in $EDITOR"),
			footerAction("n", "new", "new task"),
			footerAction("r", "reload", "reload"),
			footerAction("c", "complete", "complete task"),
			footerAction("d", "delete", "delete task"),
			helpAction("up/down/j/k", "scroll"),
			helpAction("home/end/g/G", "first/last"),
			helpAction("pgup/pgdn", "page"),
			footerAction("?", "help", "help"),
		}
	case stateFixMap, statePickSource, statePickPage:
		return m.pickerActions()
	case stateInvalid:
		actions := []hintAction{
			footerAction("e", "re-edit", "re-edit in $EDITOR"),
			footerAction("esc", "discard", "discard"),
		}
		if m.canFixTimeMap() {
			actions = append(actions, footerAction("t", "fix time-map", "fix time-map"))
		}
		if m.creating {
			actions = append(actions, footerAction("d", "change destination", "change destination"))
		}
		actions = append(actions,
			footerAction("q", "quit", "quit"),
			footerAction("?", "help", "help"),
		)
		return actions
	case stateEditorFailed:
		return []hintAction{
			footerAction("e", "re-edit", "re-edit in $EDITOR"),
			footerAction("esc", "discard", "discard"),
			footerAction("q", "quit", "quit"),
			footerAction("?", "help", "help"),
		}
	case stateSaveFailed:
		return []hintAction{
			footerAction("s/ctrl+s", "retry save", "retry save"),
			footerAction("e", "re-edit", "re-edit in $EDITOR"),
			footerAction("esc", "discard", "discard"),
			footerAction("q", "quit", "quit"),
			footerAction("?", "help", "help"),
		}
	case stateSavePartial:
		var actions []hintAction
		if m.canRepairRecovery() {
			actions = append(actions, footerAction("s/ctrl+s", "repair "+m.recovery.step, "repair "+m.recovery.step+" by block ID"))
		}
		actions = append(actions,
			footerAction("r", "reload", "reload"),
			footerAction("esc", "dismiss", "dismiss"),
			footerAction("q", "quit", "quit"),
			footerAction("?", "help", "help"),
		)
		return actions
	case stateSaveUncertain:
		return []hintAction{
			footerAction("r", "reload/inspect", "reload and inspect before any new save"),
			footerAction("esc", "discard draft", "discard draft"),
			footerAction("q", "quit", "quit"),
			footerAction("?", "help", "help"),
		}
	case stateDuplicateConfirm:
		return []hintAction{
			footerAction("y", "save anyway", "save anyway"),
			footerAction("esc", "discard", "discard"),
			footerAction("d", "change destination", "change destination"),
			footerAction("e", "re-edit", "re-edit in $EDITOR"),
			footerAction("q", "quit", "quit"),
			footerAction("?", "help", "help"),
		}
	case stateCompleteConfirm:
		return []hintAction{
			footerAction("y", "complete", "complete task"),
			footerAction("esc/n", "cancel", "cancel"),
			footerAction("q", "quit", "quit"),
			footerAction("?", "help", "help"),
		}
	case stateDeleteConfirm:
		return []hintAction{
			footerAction("y", "delete", "delete task"),
			footerAction("esc/n", "cancel", "cancel"),
			footerAction("q", "quit", "quit"),
			footerAction("?", "help", "help"),
		}
	case stateConflict:
		return m.conflictActions()
	case stateReloadFailed:
		actions := []hintAction{
			footerAction("r", "retry reload", "retry reload"),
		}
		if m.recovery != nil {
			actions = append(actions, footerAction("esc", "dismiss", "dismiss"))
		}
		actions = append(actions,
			footerAction("q", "quit", "quit"),
			footerAction("?", "help", "help"),
		)
		return actions
	case stateSaving:
		return []hintAction{
			helpAction("ctrl+c", "quit"),
			footerAction("?", "help", "help"),
		}
	}
	return nil
}

func (m Model) conflictActions() []hintAction {
	var actions []hintAction
	switch m.conflictAction {
	case actionComplete:
		if m.conflictOverwriteAllowed() {
			actions = append(actions, footerAction("o", "complete anyway", "complete anyway"))
		}
		actions = append(actions,
			footerAction("r", "reload/discard", "reload/discard"),
			footerAction("esc", "cancel", "cancel"),
		)
	case actionDelete:
		if m.conflictOverwriteAllowed() {
			actions = append(actions, footerAction("o", "delete anyway", "delete anyway"))
		}
		actions = append(actions,
			footerAction("r", "reload/discard", "reload/discard"),
			footerAction("esc", "cancel", "cancel"),
		)
	default:
		if m.conflictOverwriteAllowed() {
			actions = append(actions, footerAction("o", "overwrite", "overwrite with draft"))
		}
		actions = append(actions,
			footerAction("r", "reload/discard", "reload/discard"),
			footerAction("e", "re-edit", "re-edit in $EDITOR"),
			footerAction("esc", "discard", "discard"),
		)
	}
	actions = append(actions,
		helpAction("up/down/j/k", "scroll"),
		helpAction("pgup/pgdn", "page"),
		footerAction("q", "quit", "quit"),
		footerAction("?", "help", "help"),
	)
	return actions
}

func (m Model) pickerActions() []hintAction {
	enterKey := "enter"
	enterDesc := "select"
	if m.picker.footer == pickerApplyFooter {
		enterDesc = "apply"
	}
	if m.picker.footer == pickerDestPageFooter && m.changingDestination && m.state == statePickPage {
		enterKey = "Enter"
		enterDesc = "use and save"
	}
	if m.picker.literal {
		actions := make([]hintAction, 0, 7)
		if _, ok := m.picker.selectedEntry(); ok {
			actions = append(actions, footerAction(enterKey, enterDesc, "select/apply"))
		}
		return append(actions,
			footerAction("esc", "clear", "exit literal mode and clear filter"),
			footerAction("ctrl+u", "reset", "clear filter"),
			helpAction("backspace", "edit filter"),
			helpAction("up/down", "move"),
			helpAction("home/end/pgup/pgdn", "first/last/page"),
			helpAction("?", "type literal character"),
		)
	}
	actions := []hintAction{
		footerAction("type", "filter", "filter options"),
		footerAction("/", "literal", "literal input mode for reserved characters"),
	}
	if _, ok := m.picker.selectedEntry(); ok {
		actions = append(actions, footerAction(enterKey, enterDesc, "select/apply"))
	}
	return append(actions,
		footerAction("esc", "back", "clear filter, then back"),
		helpAction("backspace", "edit filter"),
		helpAction("up/down/j/k", "move"),
		helpAction("home/end/g/G", "first/last"),
		helpAction("pgup/pgdn", "page"),
		footerAction("q", "quit", "quit"),
		footerAction("?", "help", "help"),
	)
}

func (m Model) footerSegments() []string {
	actions := m.stateActions()
	segments := make([]string, 0, len(actions))
	for _, action := range actions {
		if !action.inFooter {
			continue
		}
		if segment := action.footerSegment(); segment != "" {
			if m.lineWidth() < 24 && action.key == "esc/q" && action.footerDesc == "back to list" {
				segment = action.key + ": back"
			}
			segments = append(segments, segment)
		}
	}
	return segments
}

func (m Model) actionsFooter() string {
	return m.footerLine(m.footerSegments())
}

func (m Model) helpTitle() string {
	switch m.state {
	case stateList:
		return "Help — Tasks"
	case stateIssues:
		return "Help — Issues"
	case stateIssueDetail:
		return "Help — Issue detail"
	case stateView:
		return "Help — Task view"
	case statePickSource, statePickPage, stateFixMap:
		return "Help — Picker"
	case stateInvalid:
		return "Help — Validation failed"
	case stateEditorFailed:
		return "Help — Editor failed"
	case stateSaveFailed:
		return "Help — Save failed"
	case stateSavePartial:
		return "Help — Partial save"
	case stateSaveUncertain:
		return "Help — Save outcome unknown"
	case stateDuplicateConfirm:
		return "Help — Duplicate task text"
	case stateCompleteConfirm:
		return "Help — Complete task"
	case stateDeleteConfirm:
		return "Help — Delete task"
	case stateConflict:
		return "Help — Remote content changed"
	case stateReloadFailed:
		return "Help — Reload failed"
	case stateSaving:
		return "Help — Working"
	default:
		return "Help"
	}
}

func (m Model) helpContextLines() []string {
	switch m.state {
	case stateCompleteConfirm:
		if len(m.actionDescendants) > 0 {
			return []string{"warning: completing this container hides pending descendants"}
		}
	case stateDeleteConfirm:
		lines := []string{"delete removes the block and all affected descendants"}
		if m.deleteScope.UnknownImpact {
			lines = append(lines, "warning: affected descendant count is unknown")
		}
		if len(m.deleteScope.BrokenRefs) > 0 {
			lines = append(lines, "warning: deletion breaks references shown in the confirmation")
		}
		return lines
	}
	return nil
}
