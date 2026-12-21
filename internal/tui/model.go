package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/table"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/termtext"
	"github.com/aries1980/lodo/internal/theme"
)

type state int

const (
	stateList state = iota
	stateView
	stateInvalid
	stateEditorFailed
	stateSaveFailed
	stateSavePartial
	stateSaveUncertain
	stateDuplicateConfirm
	stateCompleteConfirm
	stateDeleteConfirm
	stateConflict
	stateFixMap
	stateSaving
	stateReloadFailed
	statePickSource
	statePickPage
	stateIssues
	stateIssueDetail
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

type saveOutcome int

const (
	saveOutcomeFailed saveOutcome = iota
	saveOutcomePartial
	saveOutcomeUnknown
)

type saveFinishedMsg struct {
	id          string
	content     string
	err         error
	pageCreated bool
	outcome     saveOutcome
	repairStep  string
}

type repairFinishedMsg struct {
	err error
}

type reloadedMsg struct {
	data Data
	err  error
}

type staleWriteMsg struct {
	id            string
	content       string
	loaded        string
	remote        string
	found         bool
	loadedVersion blockVersion
	remoteVersion blockVersion
	hasVersion    bool
}

type addedFeedback struct {
	id           string
	destination  string
	fallbackText string
}

type saveRecovery struct {
	outcome      saveOutcome
	created      bool
	id           string
	step         string
	source       string
	sourceLabel  string
	destination  string
	content      string
	fallbackText string
	pageCreated  bool
	client       graph.Client
	canRepair    bool
	err          error
	repaired     bool
}

type destinationSnapshot struct {
	state            state
	source           string
	page             string
	pageNew          bool
	content          string
	issues           []resolve.Issue
	duplicateWarning string
	status           string
	statusPersistent bool
	prefSource       string
	prefPage         string
}

type Model struct {
	data                   Data
	ctx                    context.Context
	cancel                 context.CancelFunc
	reload                 func(context.Context) (Data, error)
	ops                    ioOps
	table                  table.Model
	tableCols              []tableColumn
	tablePad               int
	viewport               viewport.Model
	helpViewport           viewport.Model
	conflictViewport       viewport.Model
	issuesViewport         viewport.Model
	issueDetailViewport    viewport.Model
	spinner                spinner.Model
	state                  state
	width                  int
	height                 int
	selectedID             string
	editedContent          string
	issues                 []resolve.Issue
	status                 string
	statusPersistent       bool
	helpOpen               bool
	propertiesExpanded     bool
	listFilter             string
	filtering              bool
	issueFilter            string
	issueFiltering         bool
	issueSelected          int
	issuesReturnSelectedID string
	sortMode               sortMode
	picker                 pickerState
	creating               bool
	newSource              string
	newPage                string
	newPageNew             bool
	duplicateWarning       string
	changingDestination    bool
	pendingSource          string
	destinationBackup      destinationSnapshot
	pendingTmp             string
	editorBaseline         string
	editorReturn           state
	editorActive           bool
	editOrigin             state
	conflictRemote         string
	conflictLoaded         string
	conflictMissing        bool
	conflictAction         taskAction
	conflictLoadedVersion  blockVersion
	conflictRemoteVersion  blockVersion
	conflictHasVersion     bool
	actionContent          string
	reloadOrigin           state
	reloadAfterSave        bool
	reloadRecovery         bool
	recovery               *saveRecovery
	actionOrigin           state
	actionText             string
	actionDescendants      []string
	deleteID               string
	deleteText             string
	deleteScope            deleteScope
	deleteSnapshot         deleteSnapshot
	conflictSubtreeChanged bool
	reloadAction           taskAction
	reloadActionText       string
	lastSource             string
	lastPage               string
	newPrefSource          string
	newPrefPage            string
	newItemOrigin          state
	added                  *addedFeedback
	pendingRevealID        string
	th                     theme.Theme
	st                     styles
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
	helpVP := viewport.New(viewport.WithWidth(80), viewport.WithHeight(20))
	helpVP.SoftWrap = true
	conflictVP := viewport.New(viewport.WithWidth(80), viewport.WithHeight(20))
	conflictVP.SoftWrap = true
	issuesVP := viewport.New(viewport.WithWidth(80), viewport.WithHeight(20))
	issuesVP.SoftWrap = true
	issueDetailVP := viewport.New(viewport.WithWidth(80), viewport.WithHeight(20))
	issueDetailVP.SoftWrap = true
	sp := spinner.New(spinner.WithSpinner(spinner.MiniDot))
	m := Model{
		data: data, ctx: ctx, reload: reload, ops: defaultIOOps(), table: tb,
		viewport: vp, helpViewport: helpVP, conflictViewport: conflictVP, issuesViewport: issuesVP, issueDetailViewport: issueDetailVP, spinner: sp,
		state: stateList, width: 80, height: 24, th: th, st: stylesFor(th),
	}
	m.applyTableLayout()
	m.resizeOverlays()
	return m
}

func (m Model) Init() tea.Cmd {
	return m.spinner.Tick
}

func (m *Model) resizeOverlays() {
	width := m.lineWidth()
	m.helpViewport.SetWidth(width)
	m.helpViewport.SetHeight(max(m.helpViewportHeight(), 1))
	m.helpViewport.SetYOffset(m.helpViewport.YOffset())
	m.conflictViewport.SetWidth(width)
	m.conflictViewport.SetHeight(max(m.conflictViewportHeight(), 1))
	m.conflictViewport.SetYOffset(m.conflictViewport.YOffset())
	m.issuesViewport.SetWidth(width)
	m.issuesViewport.SetHeight(max(m.issuesViewportHeight(), 1))
	m.issuesViewport.SetYOffset(m.issuesViewport.YOffset())
	m.issueDetailViewport.SetWidth(width)
	m.issueDetailViewport.SetHeight(max(m.issueDetailViewportHeight(), 1))
	m.issueDetailViewport.SetYOffset(m.issueDetailViewport.YOffset())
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

func findTaskInData(data *Data, id string) (model.Task, bool) {
	for _, t := range data.Tasks {
		if t.ID == id {
			return t, true
		}
	}
	return model.Task{}, false
}

func timeMapsLabel(maps []string) string {
	if len(maps) == 0 {
		return "(global default)"
	}
	parts := make([]string, len(maps))
	for i, slug := range maps {
		parts[i] = termtext.Line(slug)
	}
	return strings.Join(parts, ", ")
}

func priorityLabel(priority model.Priority) string {
	if priority == "" {
		return "—"
	}
	return termtext.Line(string(priority))
}

func civilDateLabel(date *model.CivilDate) string {
	if date == nil {
		return "—"
	}
	return date.String()
}

func pinLabel(pin *time.Time) string {
	if pin == nil {
		return "—"
	}
	return pin.Format("2006-01-02 15:04 MST")
}

func dependsLabel(depends []string) string {
	if len(depends) == 0 {
		return "—"
	}
	parts := make([]string, len(depends))
	for i, dep := range depends {
		parts[i] = termtext.Line(dep)
	}
	return strings.Join(parts, ", ")
}

func orderLabel(order model.OrderMode) string {
	if order == "" {
		return string(model.OrderParallel)
	}
	return termtext.Line(string(order))
}

func compactSummaryFor(id string, data *Data) string {
	t, ok := findTaskInData(data, id)
	if !ok {
		return ""
	}
	parts := make([]string, 0, 5)
	if t.Container {
		parts = append(parts, "[container]")
	}
	parts = append(parts, "duration: "+formatDuration(t.Duration))
	parts = append(parts, "time-map: "+timeMapsLabel(t.TimeMaps))
	if t.Priority != "" {
		parts = append(parts, "priority: "+priorityLabel(t.Priority))
	}
	if t.Deadline != nil {
		parts = append(parts, "deadline: "+civilDateLabel(t.Deadline))
	}
	return strings.Join(parts, "  ")
}

func footerFor(id string, data *Data) string {
	t, ok := findTaskInData(data, id)
	if !ok {
		return ""
	}
	lines := []string{
		"duration: " + formatDuration(t.Duration),
		"time-map: " + timeMapsLabel(t.TimeMaps),
		"priority: " + priorityLabel(t.Priority),
		"deadline: " + civilDateLabel(t.Deadline),
		"plan-start: " + civilDateLabel(t.PlanStart),
		"plan-end: " + civilDateLabel(t.PlanEnd),
		"pin: " + pinLabel(t.Pin),
		"depends: " + dependsLabel(t.Depends),
		"order: " + orderLabel(t.Order),
		"container: " + map[bool]string{true: "yes", false: "no"}[t.Container],
	}
	if t.ParentID != "" {
		lines = append(lines, "parent: "+termtext.Line(t.ParentID))
	}
	if p, ok := data.Provenance[id]; ok {
		for _, pp := range p.Properties {
			if !pp.Inherited {
				continue
			}
			origin := termtext.Line(pp.Source)
			if sourceID := termtext.Line(pp.SourceID); sourceID != "" {
				origin += " " + sourceID
			}
			lines = append(lines, fmt.Sprintf("%s: %s (inherited %s)",
				termtext.Line(pp.Property), termtext.Line(pp.Value), origin))
		}
	}
	for i, line := range lines {
		lines[i] = termtext.Line(line)
	}
	return strings.Join(lines, "\n")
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
	m.syncViewportHeight()
	if m.propertiesExpanded && m.taskExists(m.selectedID) {
		m.viewport.SetContent(footerFor(m.selectedID, &m.data))
		return
	}
	m.viewport.SetContent(Highlight(m.rawContent(m.selectedID), m.th))
}

func (m *Model) syncViewportHeight() {
	switch m.state {
	case stateList:
		m.syncTableHeight()
	case stateView:
		m.viewport.SetHeight(m.taskViewportHeight())
	case stateIssues:
		m.issuesViewport.SetHeight(max(m.issuesViewportHeight(), 1))
	case stateIssueDetail:
		m.issueDetailViewport.SetHeight(max(m.issueDetailViewportHeight(), 1))
	case stateConflict:
		m.conflictViewport.SetHeight(max(m.conflictViewportHeight(), 1))
	case stateInvalid, stateEditorFailed, stateSaveFailed, stateSavePartial, stateSaveUncertain, stateDuplicateConfirm:
		m.viewport.SetHeight(max(m.screenViewportHeight(), 1))
	default:
		height := m.terminalHeight() - 6
		if height < 5 {
			height = 5
		}
		m.viewport.SetHeight(height)
	}
}

func (m *Model) restoreOrigin(origin state) {
	switch origin {
	case stateView:
		if m.taskExists(m.selectedID) {
			m.state = stateView
			m.refreshTaskView()
			return
		}
	case stateIssues:
		m.issueFiltering = false
		m.state = stateIssues
		m.resizeOverlays()
		m.issuesViewport.SetHeight(max(m.issuesViewportHeight(), 1))
		m.refreshIssueList()
		return
	case stateIssueDetail:
		if entry, _, ok := m.issueDetailEntry(); ok {
			m.issueFiltering = false
			m.state = stateIssueDetail
			m.resizeOverlays()
			m.issueDetailViewport.SetHeight(max(m.issueDetailViewportHeight(), 1))
			m.issueDetailViewport.SetContent(m.issueDetailBody(entry))
			return
		}
		m.issueFiltering = false
		m.state = stateIssues
		m.resizeOverlays()
		m.issuesViewport.SetHeight(max(m.issuesViewportHeight(), 1))
		m.refreshIssueList()
		return
	}
	m.state = stateList
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		viewOffset := m.viewport.YOffset()
		issuesOffset := m.issuesViewport.YOffset()
		issueDetailOffset := m.issueDetailViewport.YOffset()
		conflictOffset := m.conflictViewport.YOffset()
		helpOffset := m.helpViewport.YOffset()
		m.applyTableLayout()
		m.viewport.SetWidth(msg.Width)
		m.resizeOverlays()
		m.syncViewportHeight()
		if m.state == stateView && m.selectedID != "" {
			m.refreshTaskView()
		}
		if m.state == stateIssues {
			m.issuesViewport.SetContent(m.issuesListContent(m.visibleIssueEntries()))
		}
		if m.state == stateIssueDetail {
			if entry, _, ok := m.issueDetailEntry(); ok {
				m.issueDetailViewport.SetContent(m.issueDetailBody(entry))
			}
		}
		m.viewport.SetYOffset(viewOffset)
		m.issuesViewport.SetYOffset(issuesOffset)
		m.issueDetailViewport.SetYOffset(issueDetailOffset)
		m.conflictViewport.SetYOffset(conflictOffset)
		m.helpViewport.SetYOffset(helpOffset)
		if m.statusPersistent && m.status == confirmationResizeStatus && m.confirmationFits() {
			m.clearStatus()
		}
		return m, nil
	case editorFinishedMsg:
		return m.handleEditorFinished(msg)
	case saveFinishedMsg:
		return m.handleSaveFinished(msg)
	case repairFinishedMsg:
		return m.handleRepairFinished(msg)
	case taskActionMsg:
		return m.handleTaskAction(msg)
	case actionStaleMsg:
		return m.handleActionStale(msg)
	case reloadedMsg:
		return m.handleReloaded(msg)
	case staleWriteMsg:
		return m.handleStaleWrite(msg)
	case tea.KeyPressMsg:
		if !m.helpOpen {
			m.clearTransientStatus()
		}
		return m.updateKey(msg)
	case tea.PasteMsg:
		if m.helpOpen {
			return m, nil
		}
		if m.inPicker() {
			m.picker.appendQuery(string(msg.Content))
			return m, nil
		}
		if m.state == stateList && m.filtering {
			m.appendListFilter(string(msg.Content))
			return m, nil
		}
		if m.state == stateIssues && m.issueFiltering {
			m.appendIssueFilter(string(msg.Content))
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
	if m.state == stateView || m.state == stateInvalid || m.state == stateEditorFailed || m.state == stateSaveFailed || m.state == stateSavePartial || m.state == stateSaveUncertain || m.state == stateDuplicateConfirm || m.state == stateIssueDetail {
		var cmd tea.Cmd
		m.viewport, cmd = m.viewport.Update(msg)
		return m, cmd
	}
	return m, nil
}

func issueLine(is resolve.Issue) string {
	return fmt.Sprintf("[%s] %s: %s", termtext.Line(is.Kind), termtext.Line(is.Context), termtext.Line(is.Detail))
}

func firstActionableIssue(issues []resolve.Issue) (resolve.Issue, bool) {
	for _, is := range issues {
		if is.Kind == resolve.IssueUnknownProperty {
			continue
		}
		return is, true
	}
	return resolve.Issue{}, false
}

func issuesText(issues []resolve.Issue, st styles) string {
	if len(issues) == 0 {
		return st.ok.Render("valid.")
	}
	var sb strings.Builder
	sb.WriteString(st.err.Render(fmt.Sprintf("%d problem(s) — save blocked:", len(issues))))
	sb.WriteByte('\n')
	for _, is := range issues {
		sb.WriteString("  " + issueLine(is) + "\n")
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

func (m Model) View() tea.View {
	v := tea.NewView(m.viewContent())
	v.AltScreen = true
	return v
}

func (m Model) viewContent() string {
	var view string
	if m.helpOpen {
		view = m.viewHelp()
	} else {
		switch m.state {
		case stateList:
			view = m.viewList()
		case stateIssues:
			view = m.viewIssues()
		case stateIssueDetail:
			view = m.viewIssueDetail()
		case stateView:
			view = m.viewTask()
		case stateInvalid:
			view = m.viewInvalid()
		case stateEditorFailed:
			view = m.viewEditorFailed()
		case stateSaveFailed:
			view = m.viewSaveFailed()
		case stateSavePartial:
			view = m.viewSavePartial()
		case stateSaveUncertain:
			view = m.viewSaveUncertain()
		case stateDuplicateConfirm:
			view = m.viewDuplicateConfirm()
		case stateCompleteConfirm:
			view = m.viewCompleteConfirm()
		case stateDeleteConfirm:
			view = m.viewDeleteConfirm()
		case stateConflict:
			view = m.viewConflict()
		case stateFixMap, statePickSource, statePickPage:
			view = m.pickerView()
		case stateSaving:
			view = m.viewSaving()
		case stateReloadFailed:
			view = m.viewReloadFailed()
		}
	}
	return clampViewHeight(view, m.terminalHeight())
}
