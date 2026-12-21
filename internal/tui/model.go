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
	listFilter             string
	filtering              bool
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
	sp := spinner.New(spinner.WithSpinner(spinner.MiniDot))
	m := Model{
		data: data, ctx: ctx, reload: reload, ops: defaultIOOps(), table: tb,
		viewport: vp, helpViewport: helpVP, conflictViewport: conflictVP, issuesViewport: issuesVP, spinner: sp,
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
	height := m.height
	if height <= 0 {
		height = 24
	}
	m.helpViewport.SetWidth(width)
	helpHeight := height - 2
	if helpHeight < 1 {
		helpHeight = 1
	}
	m.helpViewport.SetHeight(helpHeight)
	m.helpViewport.SetYOffset(m.helpViewport.YOffset())
	m.conflictViewport.SetWidth(width)
	conflictHeight := height - 3
	if conflictHeight < 1 {
		conflictHeight = 1
	}
	m.conflictViewport.SetHeight(conflictHeight)
	m.conflictViewport.SetYOffset(m.conflictViewport.YOffset())
	m.issuesViewport.SetWidth(width)
	issuesHeight := height - 2
	if issuesHeight < 1 {
		issuesHeight = 1
	}
	m.issuesViewport.SetHeight(issuesHeight)
	m.issuesViewport.SetYOffset(m.issuesViewport.YOffset())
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
			parts := make([]string, len(t.TimeMaps))
			for i, slug := range t.TimeMaps {
				parts[i] = termtext.Line(slug)
			}
			maps = strings.Join(parts, ", ")
		}
		sb.WriteString("time-map: " + maps + "\n")
		if t.Priority != "" {
			sb.WriteString("priority: " + termtext.Line(string(t.Priority)) + "\n")
		}
		if t.Deadline != nil {
			sb.WriteString("deadline: " + t.Deadline.String() + "\n")
		}
		if p, ok := data.Provenance[id]; ok {
			for _, pp := range p.Properties {
				if pp.Inherited {
					fmt.Fprintf(&sb, "%s: %s (inherited %s %s)\n",
						termtext.Line(pp.Property), termtext.Line(pp.Value),
						termtext.Line(pp.Source), termtext.Line(pp.SourceID))
				}
			}
		}
	}
	return sb.String()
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
	m.viewport.SetContent(Highlight(m.rawContent(m.selectedID), m.th))
}

func (m *Model) syncViewportHeight() {
	if m.state == stateView {
		m.viewport.SetHeight(m.taskViewportHeight())
		return
	}
	height := m.terminalHeight() - 6
	if height < 5 {
		height = 5
	}
	m.viewport.SetHeight(height)
}

func (m *Model) restoreOrigin(origin state) {
	if origin == stateView && m.taskExists(m.selectedID) {
		m.state = stateView
		m.refreshTaskView()
		return
	}
	m.state = stateList
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.applyTableLayout()
		m.viewport.SetWidth(msg.Width)
		m.syncViewportHeight()
		m.resizeOverlays()
		if m.state == stateView && m.selectedID != "" {
			offset := m.viewport.YOffset()
			m.refreshTaskView()
			m.viewport.SetYOffset(offset)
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
	if m.state == stateView || m.state == stateInvalid || m.state == stateEditorFailed || m.state == stateSaveFailed || m.state == stateSavePartial || m.state == stateSaveUncertain || m.state == stateDuplicateConfirm {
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
		fmt.Fprintf(&sb, "  [%s] %s: %s\n", termtext.Line(is.Kind), termtext.Line(is.Context), termtext.Line(is.Detail))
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
