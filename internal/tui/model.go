package tui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/table"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/keep"
	"github.com/aries1980/lodo/internal/logseq"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
	"github.com/aries1980/lodo/internal/sqlite"
	"github.com/aries1980/lodo/internal/theme"
)

type state int

const (
	stateList state = iota
	stateView
	stateInvalid
	stateEditorFailed
	stateSaveFailed
	stateDuplicateConfirm
	stateDeleteConfirm
	stateConflict
	stateFixMap
	stateSaving
	stateReloadFailed
	statePickSource
	statePickPage
)

type failureKind int

const (
	failureValidation failureKind = iota
	failureEditor
	failureSave
)

const (
	newPageMarker   = "\x00new-page"
	newItemTemplate = "TODO \nduration:: \n"
)

type editorFinishedMsg struct {
	id     string
	path   string
	err    error
	create bool
}

type saveFinishedMsg struct {
	id          string
	content     string
	err         error
	pageCreated bool
}

type reloadedMsg struct {
	data Data
	err  error
}

type staleWriteMsg struct {
	id      string
	content string
	loaded  string
	remote  string
	found   bool
}

type addedFeedback struct {
	destination  string
	fallbackText string
}

type Model struct {
	data                Data
	ctx                 context.Context
	cancel              context.CancelFunc
	reload              func(context.Context) (Data, error)
	ops                 ioOps
	table               table.Model
	tableCols           []tableColumn
	tablePad            int
	viewport            viewport.Model
	spinner             spinner.Model
	state               state
	width               int
	height              int
	selectedID          string
	selectedTask        model.Task
	editedContent       string
	issues              []resolve.Issue
	status              string
	statusPersistent    bool
	helpOpen            bool
	listFilter          string
	filtering           bool
	sortMode            sortMode
	picker              pickerState
	creating            bool
	newSource           string
	newPage             string
	newPageNew          bool
	duplicateWarning    string
	changingDestination bool
	pendingTmp          string
	editorBaseline      string
	editorReturn        state
	editorActive        bool
	failure             failureKind
	conflictRemote      string
	conflictLoaded      string
	conflictMissing     bool
	reloadOrigin        state
	reloadAfterSave     bool
	actionOrigin        state
	actionID            string
	actionText          string
	deleteID            string
	deleteText          string
	reloadAction        taskAction
	reloadActionText    string
	lastSource          string
	lastPage            string
	newPrefSource       string
	newPrefPage         string
	newItemOrigin       state
	added               *addedFeedback
	th                  theme.Theme
	st                  styles
}

func formatDuration(d time.Duration) string {
	if d <= 0 {
		return "—"
	}
	s := d.String()
	if d%time.Minute == 0 {
		s = strings.TrimSuffix(s, "0s")
	}
	if d%time.Hour == 0 {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

func NewModel(ctx context.Context, data Data, reload func(context.Context) (Data, error), th theme.Theme) Model {
	if ctx == nil {
		ctx = context.Background()
	}
	tb := table.New(table.WithFocused(true))
	vp := viewport.New(viewport.WithWidth(80), viewport.WithHeight(20))
	vp.SoftWrap = true
	sp := spinner.New(spinner.WithSpinner(spinner.MiniDot))
	m := Model{
		data: data, ctx: ctx, reload: reload, ops: defaultIOOps(), table: tb, viewport: vp, spinner: sp,
		state: stateList, width: 80, height: 24, th: th, st: stylesFor(th),
	}
	m.applyTableLayout()
	return m
}

func (m Model) Init() tea.Cmd {
	return m.spinner.Tick
}

func (m Model) taskAtCursor() (model.Task, string, bool) {
	tasks := m.visibleTasks()
	idx := m.table.Cursor()
	if idx < 0 || idx >= len(tasks) {
		return model.Task{}, "", false
	}
	t := tasks[idx]
	return t, t.ID, true
}

func (m Model) rawContent(id string) string {
	if b, ok := m.data.Blocks[id]; ok && b != nil {
		return b.Content
	}
	return ""
}

func footerFor(id string, data *Data) string {
	var sb strings.Builder
	for _, t := range data.Tasks {
		if t.ID != id {
			continue
		}
		sb.WriteString("\n-- resolved --\n")
		sb.WriteString("duration: " + formatDuration(t.Duration) + "\n")
		maps := "(global default)"
		if len(t.TimeMaps) > 0 {
			maps = strings.Join(t.TimeMaps, ", ")
		}
		sb.WriteString("time-map: " + maps + "\n")
		if t.Priority != "" {
			sb.WriteString("priority: " + string(t.Priority) + "\n")
		}
		if t.Deadline != nil {
			sb.WriteString("deadline: " + t.Deadline.String() + "\n")
		}
		if p, ok := data.Provenance[id]; ok {
			for _, pp := range p.Properties {
				if pp.Inherited {
					fmt.Fprintf(&sb, "%s: %s (inherited %s %s)\n", pp.Property, pp.Value, pp.Source, pp.SourceID)
				}
			}
		}
	}
	return sb.String()
}

func sourceLabel(s run.Source) string {
	if name := strings.TrimSpace(s.Name); name != "" {
		return name
	}
	if backend := strings.TrimSpace(s.Backend); backend != "" {
		return backend
	}
	return "default"
}

func findSource(data Data, name string) (run.Source, bool) {
	for _, s := range data.Sources {
		if s.Name == name {
			return s, true
		}
	}
	return run.Source{}, false
}

type sourceCapabilities struct {
	createPage  bool
	appendBlock bool
}

func capabilitiesFor(s run.Source) sourceCapabilities {
	switch s.Backend {
	case logseq.BackendFile, logseq.BackendDB, sqlite.Backend:
		return sourceCapabilities{createPage: true, appendBlock: true}
	case keep.BackendPersonal:
		return sourceCapabilities{appendBlock: true}
	default:
		return sourceCapabilities{}
	}
}

func allowsNewPage(s run.Source) bool {
	return capabilitiesFor(s).createPage
}

func writableTaskSources(data Data) []run.Source {
	writable := make([]run.Source, 0, len(data.Sources))
	for _, s := range data.Sources {
		if capabilitiesFor(s).appendBlock {
			writable = append(writable, s)
		}
	}
	return writable
}

func isTimeMapsPageName(name, timeMapsPage string) bool {
	return timeMapsPage != "" && strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(timeMapsPage))
}

func normalizeEditorText(content string) string {
	return strings.TrimSpace(stripHintLines(content))
}

func (m *Model) setTransientStatus(text string) {
	m.status = text
	m.statusPersistent = false
}

func (m *Model) setPersistentStatus(text string) {
	m.status = text
	m.statusPersistent = true
}

func (m *Model) clearStatus() {
	m.status = ""
	m.statusPersistent = false
}

func (m *Model) clearTransientStatus() {
	if !m.statusPersistent {
		m.status = ""
	}
}

func (m Model) taskByID(id string) (model.Task, bool) {
	for _, t := range m.data.Tasks {
		if t.ID == id {
			return t, true
		}
	}
	return model.Task{}, false
}

func (m *Model) launchEditor(req editorRequest, returnState state) tea.Cmd {
	m.editorBaseline = normalizeEditorText(req.content)
	m.editorReturn = returnState
	m.editorActive = true
	path, cmd := m.ops.editor(req)
	m.pendingTmp = path
	return cmd
}

func (m *Model) resetNewItem() {
	m.creating = false
	m.newSource = ""
	m.newPage = ""
	m.newPageNew = false
	m.newPrefSource = ""
	m.newPrefPage = ""
	m.duplicateWarning = ""
	m.changingDestination = false
	m.picker.reset()
}

func (m Model) selectedTaskForDestination() (model.Task, bool) {
	if m.state == stateView || m.state == stateList {
		if m.selectedID != "" {
			for _, t := range m.data.Tasks {
				if t.ID == m.selectedID {
					return t, true
				}
			}
		}
	}
	if t, _, ok := m.taskAtCursor(); ok {
		return t, true
	}
	return model.Task{}, false
}

func (m Model) sourceIsWritable(name string) bool {
	for _, s := range writableTaskSources(m.data) {
		if s.Name == name {
			return true
		}
	}
	return false
}

func (m Model) pageForDestination(source, page string) (string, bool) {
	if page == "" {
		return "", false
	}
	input, ok := m.data.Inputs[source]
	if !ok {
		return "", false
	}
	timeMapsPage := m.data.TimeMapsPage
	if timeMapsPage == "" {
		timeMapsPage = input.TimeMapsPage
	}
	canonical, exists := canonicalPageName(input, page)
	if !exists || isTimeMapsPageName(canonical, timeMapsPage) {
		return "", false
	}
	return canonical, true
}

func (m Model) preferredDestination() (source, page string) {
	if t, ok := m.selectedTaskForDestination(); ok && m.sourceIsWritable(t.Graph) {
		if p, ok := m.pageForDestination(t.Graph, m.data.PageOf[t.ID]); ok {
			return t.Graph, p
		}
		return t.Graph, ""
	}
	if m.lastSource != "" && m.sourceIsWritable(m.lastSource) {
		if p, ok := m.pageForDestination(m.lastSource, m.lastPage); ok {
			return m.lastSource, p
		}
		return m.lastSource, ""
	}
	return "", ""
}

func (m Model) destinationSourceLabel(source string) string {
	if s, ok := findSource(m.data, source); ok {
		return sourceLabel(s)
	}
	if strings.TrimSpace(source) != "" {
		return source
	}
	return "default"
}

func (m Model) destinationLabel() string {
	if m.newSource == "" && m.newPage == "" {
		return ""
	}
	source := m.destinationSourceLabel(m.newSource)
	if m.newPage == "" {
		return source
	}
	return source + " / " + m.newPage
}

func (m Model) newTaskBreadcrumb() string {
	if m.newSource == "" && m.newPage == "" {
		return ""
	}
	dest := m.destinationLabel()
	if m.newPage == "" {
		dest += " / …"
	}
	return "New task -> " + dest
}

func taskTitleFromContent(content string) string {
	clean := cleanNewContent(content)
	marker := inferMarker(clean)
	for line := range strings.SplitSeq(clean, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || isPropLine(trimmed) || strings.HasPrefix(trimmed, "# lodo-tui:") {
			continue
		}
		if marker != "" && len(trimmed) >= len(marker) && strings.EqualFold(trimmed[:len(marker)], marker) {
			trimmed = strings.TrimSpace(trimmed[len(marker):])
		}
		return trimmed
	}
	return ""
}

func (m *Model) startNewItem() {
	origin := m.newItemOrigin
	if m.state == stateList || m.state == stateView {
		origin = m.state
	}
	prefSource, prefPage := m.preferredDestination()
	m.clearStatus()
	m.resetNewItem()
	m.newItemOrigin = origin
	m.newPrefSource = prefSource
	m.newPrefPage = prefPage
	sources := writableTaskSources(m.data)
	if len(sources) == 0 {
		if len(m.data.Sources) == 0 {
			m.setPersistentStatus("no task source configured")
		} else {
			m.setPersistentStatus("no writable task source configured")
		}
		return
	}
	if len(sources) == 1 {
		m.chooseSource(sources[0].Name)
		return
	}
	labels := make([]string, 0, len(sources))
	values := make([]string, 0, len(sources))
	cursor := 0
	for i, s := range sources {
		labels = append(labels, sourceLabel(s))
		values = append(values, s.Name)
		if prefSource != "" && s.Name == prefSource {
			cursor = i
		}
	}
	m.picker.set("Select task backend", labels, values, cursor, pickerSelectFooter)
	m.state = statePickSource
}

func (m *Model) chooseSource(name string) {
	m.newSource = name
	input, ok := m.data.Inputs[name]
	if !ok {
		m.newSource = ""
		m.state = stateList
		m.setPersistentStatus(fmt.Sprintf("task backend %q is no longer loaded", name))
		return
	}
	timeMapsPage := m.data.TimeMapsPage
	if timeMapsPage == "" {
		timeMapsPage = input.TimeMapsPage
	}
	var labels, values []string
	for _, p := range input.Pages {
		if p == nil || isTimeMapsPageName(p.Name, timeMapsPage) {
			continue
		}
		labels = append(labels, p.Name)
		values = append(values, p.Name)
	}
	source, found := findSource(m.data, name)
	creatable := found && allowsNewPage(source)
	if len(values) == 0 && !creatable {
		m.newSource = ""
		m.state = stateList
		label := name
		if found {
			label = sourceLabel(source)
		}
		m.setPersistentStatus(fmt.Sprintf("no task lists in %s", label))
		return
	}
	cursor := 0
	if name == m.newPrefSource && m.newPrefPage != "" {
		for i, v := range values {
			if strings.EqualFold(strings.TrimSpace(v), strings.TrimSpace(m.newPrefPage)) {
				cursor = i
				break
			}
		}
	}
	m.picker.set("Select task list", labels, values, cursor, pickerSelectFooter)
	m.picker.creatable = creatable
	m.picker.timeMapsPage = timeMapsPage
	m.state = statePickPage
}

func (m *Model) startNewEditor(page string, newPage bool) tea.Cmd {
	if newPage {
		page = strings.TrimSpace(page)
	} else if input, ok := m.data.Inputs[m.newSource]; ok {
		page, _ = canonicalPageName(input, page)
	}
	m.newPage = page
	m.newPageNew = newPage
	m.creating = true
	m.state = stateList
	m.clearStatus()
	m.lastSource = m.newSource
	m.lastPage = page
	template := m.newTaskTemplate()
	m.editedContent = template
	target := m.destinationLabel()
	return m.launchEditor(editorRequest{content: template, create: true, target: target, timeMaps: TimeMapSlugs(&m.data)}, stateList)
}

func (m Model) newTaskTemplate() string {
	if strings.TrimSpace(m.data.NewTaskTemplate) != "" {
		return m.data.NewTaskTemplate
	}
	return newItemTemplate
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
}

func ensureIssues(issues []resolve.Issue, context, detail string) []resolve.Issue {
	if len(issues) > 0 {
		return issues
	}
	return []resolve.Issue{{Kind: resolve.IssueBadProperty, Context: context, Detail: detail}}
}

func (m *Model) submitDraft(content string) (tea.Model, tea.Cmd) {
	m.editedContent = content
	m.clearConflict()
	cmd, issues, warnings := m.prepareSaveDetailed(content)
	if len(issues) > 0 {
		m.state = stateInvalid
		m.failure = failureValidation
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
	m.changingDestination = false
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
		m.failure = failureEditor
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
		if m.editorReturn == stateInvalid || m.editorReturn == stateConflict || m.editorReturn == stateDuplicateConfirm {
			m.state = m.editorReturn
			return m, nil
		}
		m.issues = nil
		m.clearStatus()
		if msg.create {
			origin := m.newItemOrigin
			m.resetNewItem()
			m.editedContent = ""
			if origin == stateView && m.selectedID != "" {
				m.state = stateView
				m.refreshTaskView()
				return m, nil
			}
			m.state = stateList
			return m, nil
		}
		m.selectedID = msg.id
		m.editedContent = ""
		if m.editorReturn == stateView {
			m.state = stateView
			m.refreshTaskView()
		} else {
			m.state = stateList
		}
		return m, nil
	}

	if msg.create {
		return m.submitDraft(cleanNewContent(string(raw)))
	}
	m.selectedID = msg.id
	m.editedContent = stripHintLines(string(raw))
	return m.submitDraft(m.editedContent)
}

func (m Model) taskExists(id string) bool {
	if id == "" {
		return false
	}
	for _, t := range m.data.Tasks {
		if t.ID == id {
			return true
		}
	}
	return false
}

func (m *Model) refreshTaskView() {
	m.viewport.SetContent(Highlight(m.rawContent(m.selectedID), m.th))
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		h := msg.Height - 6
		if h < 5 {
			h = 5
		}
		m.applyTableLayout()
		m.viewport.SetWidth(msg.Width)
		m.viewport.SetHeight(h)
		if m.state == stateView && m.selectedID != "" {
			offset := m.viewport.YOffset()
			m.refreshTaskView()
			m.viewport.SetYOffset(offset)
		}
		return m, nil
	case editorFinishedMsg:
		return m.handleEditorFinished(msg)
	case saveFinishedMsg:
		if msg.err != nil {
			m.state = stateSaveFailed
			m.failure = failureSave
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
				destination:  m.destinationLabel(),
				fallbackText: taskTitleFromContent(msg.content),
			}
		}
		m.state = stateSaving
		m.setTransientStatus("reloading…")
		m.reloadOrigin = stateList
		m.reloadAfterSave = true
		return m, reloadCmd(m.ctx, m.reload)
	case taskActionMsg:
		if msg.err != nil {
			m.state = m.actionOrigin
			if m.state != stateView && m.state != stateList {
				m.state = stateList
			}
			m.setPersistentStatus(msg.action.failureStatus(msg.err))
			return m, nil
		}
		m.reloadOrigin = stateList
		m.reloadAfterSave = true
		m.reloadAction = msg.action
		m.reloadActionText = msg.text
		m.state = stateSaving
		m.setTransientStatus("reloading…")
		return m, reloadCmd(m.ctx, m.reload)
	case reloadedMsg:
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
		m.data = msg.data
		m.applyTableLayout()
		m.refreshList(m.selectedID)
		if m.reloadAfterSave {
			added := m.added
			action := m.reloadAction
			actionText := m.reloadActionText
			m.added = nil
			m.reloadAction = actionNone
			m.reloadActionText = ""
			m.actionID = ""
			m.actionText = ""
			m.deleteID = ""
			m.deleteText = ""
			m.resetNewItem()
			m.state = stateList
			m.setTransientStatus("saved.")
			if action != actionNone {
				m.setTransientStatus(fmt.Sprintf("%s %q.", action.past(), actionText))
			}
			if added != nil {
				text := added.fallbackText
				for _, t := range msg.data.Tasks {
					if t.ID == m.selectedID {
						text = t.Text
						break
					}
				}
				m.setTransientStatus(fmt.Sprintf("Added %q to %s", text, added.destination))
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
	case staleWriteMsg:
		m.state = stateConflict
		m.selectedID = msg.id
		m.editedContent = msg.content
		m.conflictLoaded = msg.loaded
		m.conflictRemote = msg.remote
		m.conflictMissing = !msg.found
		m.issues = nil
		m.setPersistentStatus("remote content changed; save blocked")
		return m, nil
	case tea.KeyPressMsg:
		if !m.helpOpen {
			m.clearTransientStatus()
		}
		return m.updateKey(msg)
	case tea.PasteMsg:
		if m.inPicker() {
			m.picker.appendQuery(string(msg.Content))
			return m, nil
		}
		if m.state == stateList && m.filtering {
			m.appendListFilter(string(msg.Content))
			return m, nil
		}
		return m, nil
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	}
	if m.state == stateList {
		var cmd tea.Cmd
		m.table, cmd = m.table.Update(msg)
		return m, cmd
	}
	if m.state == stateView || m.state == stateInvalid || m.state == stateEditorFailed || m.state == stateSaveFailed || m.state == stateDuplicateConfirm {
		var cmd tea.Cmd
		m.viewport, cmd = m.viewport.Update(msg)
		return m, cmd
	}
	return m, nil
}

func issuesText(issues []resolve.Issue, st styles) string {
	if len(issues) == 0 {
		return st.ok.Render("valid.")
	}
	var sb strings.Builder
	sb.WriteString(st.err.Render(fmt.Sprintf("%d problem(s) — save blocked:", len(issues))))
	sb.WriteByte('\n')
	for _, is := range issues {
		fmt.Fprintf(&sb, "  [%s] %s: %s\n", is.Kind, is.Context, is.Detail)
	}
	sb.WriteString(st.dim.Render(validationHints(issues)))
	return sb.String()
}

func hasIssueKind(issues []resolve.Issue, kinds ...string) bool {
	for _, is := range issues {
		for _, kind := range kinds {
			if is.Kind == kind {
				return true
			}
		}
	}
	return false
}

func (m Model) canFixTimeMap() bool {
	return hasIssueKind(m.issues, resolve.IssueUnknownTimeMap)
}

func validationHints(issues []resolve.Issue) string {
	hints := []string{"e: re-edit"}
	if hasIssueKind(issues, resolve.IssueUnknownTimeMap) {
		hints = append(hints, "t: fix time-map")
	}
	hints = append(hints, "esc: discard")
	return strings.Join(hints, "  ")
}

func editorHints() string {
	return "e: re-edit  esc: discard"
}

func saveHints() string {
	return "s/ctrl+s: retry save  e: re-edit  esc: discard"
}

func (m *Model) startDestinationChange() {
	if !m.creating {
		return
	}
	sources := writableTaskSources(m.data)
	if len(sources) == 0 {
		return
	}
	m.changingDestination = true
	m.duplicateWarning = ""
	m.issues = nil
	m.clearStatus()
	m.newPrefSource = m.newSource
	m.newPrefPage = m.newPage
	if len(sources) == 1 {
		m.chooseSource(sources[0].Name)
		return
	}
	labels := make([]string, 0, len(sources))
	values := make([]string, 0, len(sources))
	cursor := 0
	for i, s := range sources {
		labels = append(labels, sourceLabel(s))
		values = append(values, s.Name)
		if m.newSource != "" && s.Name == m.newSource {
			cursor = i
		}
	}
	m.picker.set("Select task backend", labels, values, cursor, pickerSelectFooter)
	m.state = statePickSource
}

func (m *Model) cancelNewItemFlow() (tea.Model, tea.Cmd) {
	origin := m.newItemOrigin
	m.resetNewItem()
	if origin == stateView && m.selectedID != "" {
		m.state = stateView
		m.refreshTaskView()
		return *m, nil
	}
	m.state = stateList
	m.clearStatus()
	return *m, nil
}

func (m *Model) discardDraft() (tea.Model, tea.Cmd) {
	m.editedContent = ""
	m.issues = nil
	m.clearStatus()
	m.clearConflict()
	if m.creating {
		origin := m.newItemOrigin
		m.resetNewItem()
		if origin == stateView && m.selectedID != "" {
			m.state = stateView
			m.refreshTaskView()
			return *m, nil
		}
		m.state = stateList
		return *m, nil
	}
	m.state = stateList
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

func (m Model) updateKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if m.helpOpen {
		if key == "ctrl+c" {
			return m.quit()
		}
		m.helpOpen = false
		return m, nil
	}
	if key == "?" && (m.state != stateList || !m.filtering) {
		m.helpOpen = true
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
			}
			return m, nil
		case "enter":
			t, id, ok := m.taskAtCursor()
			if !ok {
				return m, nil
			}
			m.selectedID = id
			m.selectedTask = t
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
	case stateView:
		switch key {
		case "esc", "q":
			m.clearStatus()
			m.state = stateList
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
	case stateDeleteConfirm:
		switch key {
		case "y", "Y":
			return m.confirmDelete()
		case "esc", "n", "N":
			return m.cancelDelete()
		case "ctrl+c", "q":
			return m.quit()
		}
		return m, nil
	case stateConflict:
		switch key {
		case "esc":
			return m.discardDraft()
		case "e":
			return m, m.launchEditor(m.editorRequestForDraft(), stateConflict)
		case "o":
			m.clearConflict()
			m.issues = nil
			m.state = stateSaving
			m.setTransientStatus("saving…")
			return m, m.ops.saveEdited(m.ctx, m.data, m.selectedID, m.editedContent)
		case "r":
			m.clearConflict()
			m.editedContent = ""
			m.issues = nil
			m.reloadOrigin = stateList
			m.reloadAfterSave = false
			m.state = stateSaving
			m.setTransientStatus("reloading…")
			return m, reloadCmd(m.ctx, m.reload)
		case "ctrl+c", "q":
			return m.quit()
		}
		return m, nil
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
			m.reloadOrigin = stateReloadFailed
			m.reloadAfterSave = true
			m.state = stateSaving
			m.setTransientStatus("reloading…")
			return m, reloadCmd(m.ctx, m.reload)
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

func (m Model) updatePickerKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	page := m.pickerWindowSize()
	if page < 1 {
		page = 1
	}
	switch key {
	case "ctrl+c":
		return m.quit()
	case "esc":
		if m.picker.query != "" {
			m.picker.clearQuery()
			return m, nil
		}
		if m.changingDestination {
			if m.state == statePickPage && len(writableTaskSources(m.data)) > 1 {
				m.startDestinationChange()
				return m, nil
			}
			m.changingDestination = false
			return m.submitDraft(m.editedContent)
		}
		switch m.state {
		case stateFixMap:
			m.state = stateInvalid
		case statePickPage:
			if len(writableTaskSources(m.data)) > 1 {
				m.startNewItem()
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
		if m.picker.query == "" {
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
				page = strings.TrimSpace(m.picker.query)
				isNew = true
			}
			if m.changingDestination {
				m.changingDestination = false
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
	if m.picker.query == "" {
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
func (m Model) View() tea.View {
	v := tea.NewView(m.viewContent())
	v.AltScreen = true
	return v
}

func (m Model) viewContent() string {
	if m.helpOpen {
		return m.viewHelp()
	}
	switch m.state {
	case stateList:
		return m.viewList()
	case stateView:
		return m.viewTask()
	case stateInvalid:
		return m.viewInvalid()
	case stateEditorFailed:
		return m.viewEditorFailed()
	case stateSaveFailed:
		return m.viewSaveFailed()
	case stateDuplicateConfirm:
		return m.viewDuplicateConfirm()
	case stateDeleteConfirm:
		return m.viewDeleteConfirm()
	case stateConflict:
		return m.viewConflict()
	case stateFixMap, statePickSource, statePickPage:
		return m.pickerView()
	case stateSaving:
		return m.viewSaving()
	case stateReloadFailed:
		return m.viewReloadFailed()
	default:
		return ""
	}
}
