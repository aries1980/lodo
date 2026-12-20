package tui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"charm.land/bubbles/v2/table"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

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
	stateFixMap
	stateSaving
	stateReloadFailed
	statePickSource
	statePickPage
	stateNewPageName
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
	id      string
	content string
	err     error
}

type reloadedMsg struct {
	data Data
	err  error
}

type Model struct {
	data          Data
	ctx           context.Context
	cancel        context.CancelFunc
	reload        func(context.Context) (Data, error)
	table         table.Model
	viewport      viewport.Model
	state         state
	width         int
	height        int
	selectedID    string
	selectedTask  model.Task
	editedContent string
	issues        []resolve.Issue
	status        string
	fixOptions    []string
	fixValues     []string
	fixCursor     int
	fixForID      string
	pickOptions   []string
	pickValues    []string
	pickCursor    int
	pickTitle     string
	creating      bool
	newSource     string
	newPage       string
	newPageNew    bool
	pageField     textinput.Model
	pendingTmp    string
	th            theme.Theme
	st            styles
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

func formatTaskRow(t model.Task) table.Row {
	dur := formatDuration(t.Duration)
	maps := "(default)"
	if len(t.TimeMaps) > 0 {
		maps = strings.Join(t.TimeMaps, ", ")
	}
	pri := "—"
	if t.Priority != "" {
		pri = string(t.Priority)
	}
	dead := "—"
	if t.Deadline != nil {
		dead = t.Deadline.String()
	}
	graph := t.Graph
	if graph == "" {
		graph = "—"
	}
	return table.Row{t.Text, graph, dur, maps, pri, dead}
}

func buildTable(tasks []model.Task, th theme.Theme) table.Model {
	cols := []table.Column{
		{Title: "Task", Width: 44},
		{Title: "Graph", Width: 10},
		{Title: "Duration", Width: 10},
		{Title: "Time Maps", Width: 22},
		{Title: "Pri", Width: 5},
		{Title: "Deadline", Width: 12},
	}
	rows := make([]table.Row, 0, len(tasks))
	for _, t := range tasks {
		rows = append(rows, formatTaskRow(t))
	}
	tb := table.New(
		table.WithColumns(cols),
		table.WithRows(rows),
		table.WithFocused(true),
		table.WithHeight(20),
	)
	s := table.DefaultStyles()
	border := "8"
	selFg := "15"
	selBg := "8"
	if !th.Concrete {
		if th.Palette.TableBorder != "" {
			border = th.Palette.TableBorder
		}
		if th.Palette.TableSelFg != "" {
			selFg = th.Palette.TableSelFg
		}
		if th.Palette.TableSelBg != "" {
			selBg = th.Palette.TableSelBg
		}
	}
	s.Header = s.Header.BorderStyle(lipgloss.NormalBorder()).BorderForeground(lipgloss.Color(border)).BorderBottom(true).Bold(true)
	if th.Concrete {
		s.Selected = s.Selected.Bold(false)
	} else {
		s.Selected = s.Selected.Foreground(lipgloss.Color(selFg)).Background(lipgloss.Color(selBg)).Bold(false)
	}
	tb.SetStyles(s)
	return tb
}

const pageInputPrompt = "Name: "

func pageInputWidth(total int) int {
	w := total - len(pageInputPrompt)
	if w < 1 {
		w = 1
	}
	return w
}

func newPageInput(width int) textinput.Model {
	ti := textinput.New()
	ti.Prompt = pageInputPrompt
	ti.SetWidth(pageInputWidth(width))
	return ti
}

func NewModel(ctx context.Context, data Data, reload func(context.Context) (Data, error), th theme.Theme) Model {
	if ctx == nil {
		ctx = context.Background()
	}
	tb := buildTable(data.Tasks, th)
	vp := viewport.New(viewport.WithWidth(80), viewport.WithHeight(20))
	return Model{
		data: data, ctx: ctx, reload: reload, table: tb, viewport: vp,
		state: stateList, width: 80, height: 24, th: th, st: stylesFor(th),
		pageField: newPageInput(80),
	}
}

func (m Model) Init() tea.Cmd {
	return nil
}

func (m Model) taskAtCursor() (model.Task, string, bool) {
	idx := m.table.Cursor()
	if idx < 0 || idx >= len(m.data.Tasks) {
		return model.Task{}, "", false
	}
	t := m.data.Tasks[idx]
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

func pageExists(input resolve.Input, name string) bool {
	for _, p := range input.Pages {
		if p != nil && strings.EqualFold(strings.TrimSpace(p.Name), name) {
			return true
		}
	}
	return false
}

func (m *Model) resetPageInput() {
	m.pageField.Reset()
	m.pageField.Blur()
}

func (m *Model) resetNewItem() {
	m.creating = false
	m.newSource = ""
	m.newPage = ""
	m.newPageNew = false
	m.resetPageInput()
	m.pickOptions = nil
	m.pickValues = nil
	m.pickCursor = 0
	m.pickTitle = ""
}

func (m *Model) startNewItem() {
	m.status = ""
	m.resetNewItem()
	sources := writableTaskSources(m.data)
	if len(sources) == 0 {
		if len(m.data.Sources) == 0 {
			m.status = "no task source configured"
		} else {
			m.status = "no writable task source configured"
		}
		return
	}
	if len(sources) == 1 {
		m.chooseSource(sources[0].Name)
		return
	}
	labels := make([]string, 0, len(sources))
	values := make([]string, 0, len(sources))
	for _, s := range sources {
		labels = append(labels, sourceLabel(s))
		values = append(values, s.Name)
	}
	m.pickOptions = labels
	m.pickValues = values
	m.pickCursor = 0
	m.pickTitle = "Select task backend"
	m.state = statePickSource
}

func (m *Model) chooseSource(name string) {
	m.newSource = name
	input, ok := m.data.Inputs[name]
	if !ok {
		m.newSource = ""
		m.state = stateList
		m.status = fmt.Sprintf("task backend %q is no longer loaded", name)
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
	if found && allowsNewPage(source) {
		labels = append(labels, "+ new page…")
		values = append(values, newPageMarker)
	}
	if len(values) == 0 {
		m.newSource = ""
		m.state = stateList
		label := name
		if found {
			label = sourceLabel(source)
		}
		m.status = fmt.Sprintf("no task lists in %s", label)
		return
	}
	m.pickOptions = labels
	m.pickValues = values
	m.pickCursor = 0
	m.pickTitle = "Select task list"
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
	m.selectedID = ""
	m.state = stateList
	m.status = ""
	m.editedContent = newItemTemplate
	path, cmd := newItemEditorCmd(newItemTemplate)
	m.pendingTmp = path
	return cmd
}

func editorCmd(id, content string) (string, tea.Cmd) {
	return editorCmdWith(id, content, false)
}

func newItemEditorCmd(content string) (string, tea.Cmd) {
	return editorCmdWith("", content, true)
}

func editorCmdWith(id, content string, create bool) (string, tea.Cmd) {
	tmp, err := os.CreateTemp("", "lodo-*.md")
	if err != nil {
		return "", func() tea.Msg {
			return editorFinishedMsg{id: id, err: err, create: create}
		}
	}
	hint := "# lodo-tui: edit full block, save+quit to validate. Lines starting with '# lodo-tui:' are stripped.\n"
	if create {
		hint = "# lodo-tui: new task, save+quit to validate. Lines starting with '# lodo-tui:' are stripped.\n"
	}
	if _, err := tmp.WriteString(content + "\n\n" + hint); err != nil {
		_ = tmp.Close()
		return tmp.Name(), func() tea.Msg {
			return editorFinishedMsg{id: id, path: tmp.Name(), err: err, create: create}
		}
	}
	_ = tmp.Close()
	path := tmp.Name()
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
	}
	cmd := exec.Command("sh", "-c", editor+" \"$1\"", "lodo-tui-sh", path)
	return path, tea.ExecProcess(cmd, func(err error) tea.Msg {
		return editorFinishedMsg{id: id, path: path, err: err, create: create}
	})
}

func saveCmd(ctx context.Context, data Data, id, content string) tea.Cmd {
	return func() tea.Msg {
		graph := data.GraphOf[id]
		var found bool
		for _, s := range data.Sources {
			if s.Name == graph {
				if err := s.Client.UpdateBlock(ctx, id, stripHintLines(content)); err != nil {
					return saveFinishedMsg{id: id, content: content, err: err}
				}
				found = true
				break
			}
		}
		if !found {
			return saveFinishedMsg{id: id, content: content, err: fmt.Errorf("no task source for graph %q", graph)}
		}
		return saveFinishedMsg{id: id, content: content}
	}
}

func newItemSaveCmd(ctx context.Context, data Data, sourceName, page string, createPage bool, content string) tea.Cmd {
	return func() tea.Msg {
		source, found := findSource(data, sourceName)
		if !found || source.Client == nil {
			return saveFinishedMsg{content: content, err: fmt.Errorf("no task source for graph %q", sourceName)}
		}
		if createPage {
			if _, err := source.Client.CreatePage(ctx, page); err != nil {
				if p, pageErr := source.Client.Page(ctx, "", page); pageErr != nil || p == nil {
					return saveFinishedMsg{content: content, err: err}
				}
			}
		}
		block, err := source.Client.AppendBlock(ctx, page, content)
		if err != nil {
			return saveFinishedMsg{content: content, err: err}
		}
		id := ""
		if block != nil {
			id = block.UUID
		}
		return saveFinishedMsg{id: id, content: content}
	}
}

func reloadCmd(ctx context.Context, reload func(context.Context) (Data, error)) tea.Cmd {
	return func() tea.Msg {
		d, err := reload(ctx)
		return reloadedMsg{data: d, err: err}
	}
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

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.table.SetWidth(msg.Width)
		h := msg.Height - 6
		if h < 5 {
			h = 5
		}
		m.table.SetHeight(h)
		m.pageField.SetWidth(pageInputWidth(msg.Width))
		m.viewport.SetWidth(msg.Width)
		m.viewport.SetHeight(h)
		return m, nil
	case editorFinishedMsg:
		if msg.err != nil {
			m.cleanupEditorFile(msg.path)
			m.state = stateInvalid
			if !msg.create {
				m.selectedID = msg.id
			}
			m.issues = []resolve.Issue{{Kind: "editor", Context: "editor", Detail: msg.err.Error()}}
			m.status = "editor failed: " + msg.err.Error()
			m.viewport.SetContent(issuesText(m.issues, m.st))
			m.viewport.GotoTop()
			return m, nil
		}
		raw, err := os.ReadFile(msg.path)
		m.cleanupEditorFile(msg.path)
		if err != nil {
			m.state = stateInvalid
			if !msg.create {
				m.selectedID = msg.id
			}
			m.issues = []resolve.Issue{{Kind: "editor-read", Context: "editor", Detail: err.Error()}}
			m.status = "cannot read temp file: " + err.Error()
			m.viewport.SetContent(issuesText(m.issues, m.st))
			m.viewport.GotoTop()
			return m, nil
		}
		if msg.create {
			clean := cleanNewContent(string(raw))
			m.editedContent = clean
			_, issues, ok := ValidateNew(&m.data, m.newSource, m.newPage, clean)
			if ok {
				m.state = stateSaving
				m.status = "saving…"
				return m, newItemSaveCmd(m.ctx, m.data, m.newSource, m.newPage, m.newPageNew, clean)
			}
			m.state = stateInvalid
			m.issues = issues
			m.status = "validation failed; save blocked"
			m.viewport.SetContent(Highlight(clean, m.th) + "\n\n" + issuesText(issues, m.st))
			m.viewport.GotoTop()
			return m, nil
		}
		edited := string(raw)
		m.editedContent = stripHintLines(edited)
		_, issues, ok := ValidateEdited(&m.data, msg.id, edited)
		if ok {
			m.state = stateSaving
			m.selectedID = msg.id
			m.status = "saving…"
			return m, saveCmd(m.ctx, m.data, msg.id, m.editedContent)
		}
		m.state = stateInvalid
		m.selectedID = msg.id
		m.issues = issues
		m.status = "validation failed; save blocked"
		m.viewport.SetContent(Highlight(m.editedContent, m.th) + "\n\n" + issuesText(issues, m.st))
		m.viewport.GotoTop()
		return m, nil
	case saveFinishedMsg:
		if msg.err != nil {
			m.state = stateInvalid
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
			m.status = "save failed: " + msg.err.Error()
			m.viewport.SetContent(Highlight(msg.content, m.th) + "\n\n" + issuesText(m.issues, m.st))
			m.viewport.GotoTop()
			return m, nil
		}
		if m.creating {
			m.selectedID = msg.id
		}
		m.state = stateSaving
		m.status = "reloading…"
		return m, reloadCmd(m.ctx, m.reload)
	case reloadedMsg:
		if msg.err != nil {
			m.state = stateReloadFailed
			m.status = "reload failed: " + msg.err.Error()
			return m, nil
		}
		m.data = msg.data
		m.table.SetRows(rowsFromTasks(msg.data.Tasks))
		restored := false
		if m.selectedID != "" {
			for i, t := range msg.data.Tasks {
				if t.ID == m.selectedID {
					m.table.SetCursor(i)
					restored = true
					break
				}
			}
		}
		if !restored && len(msg.data.Tasks) == 0 {
			m.selectedID = ""
		}
		m.resetNewItem()
		m.state = stateList
		m.status = "saved."
		m.editedContent = ""
		m.issues = nil
		return m, nil
	case tea.KeyPressMsg:
		return m.updateKey(msg)
	case tea.PasteMsg:
		if m.state == stateNewPageName {
			var cmd tea.Cmd
			m.pageField, cmd = m.pageField.Update(msg)
			return m, cmd
		}
		return m, nil
	}
	if m.state == stateNewPageName {
		var cmd tea.Cmd
		m.pageField, cmd = m.pageField.Update(msg)
		return m, cmd
	}
	if m.state == stateList {
		var cmd tea.Cmd
		m.table, cmd = m.table.Update(msg)
		return m, cmd
	}
	if m.state == stateView || m.state == stateInvalid {
		var cmd tea.Cmd
		m.viewport, cmd = m.viewport.Update(msg)
		return m, cmd
	}
	return m, nil
}

func rowsFromTasks(tasks []model.Task) []table.Row {
	rows := make([]table.Row, 0, len(tasks))
	for _, t := range tasks {
		rows = append(rows, formatTaskRow(t))
	}
	return rows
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
	sb.WriteString(st.dim.Render("e: re-edit  t: fix time-map  esc: discard"))
	return sb.String()
}

func (m Model) updateKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	switch m.state {
	case stateList:
		switch key {
		case "ctrl+c", "q":
			return m.quit()
		case "enter":
			t, id, ok := m.taskAtCursor()
			if !ok {
				return m, nil
			}
			m.selectedID = id
			m.selectedTask = t
			m.state = stateView
			content := Highlight(m.rawContent(id), m.th) + footerFor(id, &m.data)
			m.viewport.SetContent(content)
			m.viewport.GotoTop()
			return m, nil
		case "e":
			_, id, ok := m.taskAtCursor()
			if !ok {
				return m, nil
			}
			m.selectedID = id
			path, cmd := editorCmd(id, m.rawContent(id))
			m.pendingTmp = path
			return m, cmd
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
			m.state = stateList
			return m, nil
		case "e":
			path, cmd := editorCmd(m.selectedID, m.rawContent(m.selectedID))
			m.pendingTmp = path
			return m, cmd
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
			m.state = stateList
			m.editedContent = ""
			m.issues = nil
			m.status = ""
			if m.creating {
				m.resetNewItem()
				m.selectedID = ""
			}
			return m, nil
		case "e":
			var path string
			var cmd tea.Cmd
			if m.creating {
				path, cmd = newItemEditorCmd(m.editedContent)
			} else {
				path, cmd = editorCmd(m.selectedID, m.editedContent)
			}
			m.pendingTmp = path
			return m, cmd
		case "t":
			slugs := TimeMapSlugs(&m.data)
			m.fixOptions = append([]string{"(default — clear time-map::)"}, slugs...)
			m.fixValues = append([]string{""}, slugs...)
			m.fixCursor = 0
			m.fixForID = m.selectedID
			m.state = stateFixMap
			return m, nil
		case "ctrl+c", "q":
			return m.quit()
		default:
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			return m, cmd
		}
	case stateFixMap:
		switch key {
		case "esc":
			m.state = stateInvalid
			return m, nil
		case "up", "k":
			if m.fixCursor > 0 {
				m.fixCursor--
			}
			return m, nil
		case "down", "j":
			if m.fixCursor < len(m.fixOptions)-1 {
				m.fixCursor++
			}
			return m, nil
		case "enter":
			val := m.fixValues[m.fixCursor]
			patched := PatchTimeMap(m.editedContent, val, val == "")
			m.editedContent = patched
			if m.creating {
				_, issues, ok := ValidateNew(&m.data, m.newSource, m.newPage, patched)
				if ok {
					m.state = stateSaving
					m.status = "saving…"
					return m, newItemSaveCmd(m.ctx, m.data, m.newSource, m.newPage, m.newPageNew, patched)
				}
				m.state = stateInvalid
				m.issues = issues
				m.status = "validation failed; save blocked"
				m.viewport.SetContent(Highlight(patched, m.th) + "\n\n" + issuesText(issues, m.st))
				m.viewport.GotoTop()
				return m, nil
			}
			_, issues, ok := ValidateEdited(&m.data, m.fixForID, patched)
			if ok {
				m.state = stateSaving
				m.selectedID = m.fixForID
				m.status = "saving…"
				return m, saveCmd(m.ctx, m.data, m.fixForID, patched)
			}
			m.state = stateInvalid
			m.selectedID = m.fixForID
			m.issues = issues
			m.status = "validation failed; save blocked"
			m.viewport.SetContent(Highlight(patched, m.th) + "\n\n" + issuesText(issues, m.st))
			m.viewport.GotoTop()
			return m, nil
		case "ctrl+c", "q":
			return m.quit()
		}
	case statePickSource, statePickPage:
		switch key {
		case "esc":
			if m.state == statePickPage && len(writableTaskSources(m.data)) > 1 {
				m.startNewItem()
				return m, nil
			}
			m.resetNewItem()
			m.state = stateList
			m.status = ""
			return m, nil
		case "ctrl+c", "q":
			return m.quit()
		case "up", "k":
			if m.pickCursor > 0 {
				m.pickCursor--
			}
			return m, nil
		case "down", "j":
			if m.pickCursor < len(m.pickOptions)-1 {
				m.pickCursor++
			}
			return m, nil
		case "enter":
			if len(m.pickValues) == 0 {
				return m, nil
			}
			val := m.pickValues[m.pickCursor]
			if m.state == statePickSource {
				m.chooseSource(val)
				return m, nil
			}
			if val == newPageMarker {
				m.state = stateNewPageName
				m.pageField.Reset()
				m.status = ""
				return m, m.pageField.Focus()
			}
			return m, m.startNewEditor(val, false)
		}
		return m, nil
	case stateNewPageName:
		switch {
		case key == "ctrl+c":
			return m.quit()
		case msg.Code == tea.KeyEsc:
			m.resetPageInput()
			m.state = statePickPage
			m.status = ""
			return m, nil
		case msg.Code == tea.KeyEnter:
			name := strings.TrimSpace(m.pageField.Value())
			if name == "" {
				m.status = "page name is required"
				return m, nil
			}
			input := m.data.Inputs[m.newSource]
			timeMapsPage := m.data.TimeMapsPage
			if timeMapsPage == "" {
				timeMapsPage = input.TimeMapsPage
			}
			if isTimeMapsPageName(name, timeMapsPage) {
				m.status = "cannot add tasks to the Time Maps page"
				return m, nil
			}
			if pageExists(input, name) {
				m.status = fmt.Sprintf("page %q already exists", name)
				return m, nil
			}
			m.resetPageInput()
			return m, m.startNewEditor(name, true)
		default:
			var cmd tea.Cmd
			m.pageField, cmd = m.pageField.Update(msg)
			return m, cmd
		}
	case stateSaving:
		if key == "ctrl+c" {
			return m.quit()
		}
		return m, nil
	case stateReloadFailed:
		switch key {
		case "r":
			m.state = stateSaving
			m.status = "reloading…"
			return m, reloadCmd(m.ctx, m.reload)
		case "ctrl+c", "q":
			return m.quit()
		}
		return m, nil
	}
	return m, nil
}

func (m Model) pickWindow() (start, end int, moreAbove, moreBelow bool) {
	n := len(m.pickOptions)
	if n == 0 {
		return 0, 0, false, false
	}
	cursor := m.pickCursor
	if cursor < 0 {
		cursor = 0
	}
	if cursor >= n {
		cursor = n - 1
	}
	height := m.height
	if height <= 0 {
		height = 24
	}
	avail := height - 2
	if avail < 1 {
		avail = 1
	}
	if n <= avail {
		return 0, n, false, false
	}
	indicatorLines := 0
	if avail >= 3 {
		indicatorLines = 2
	}
	win := avail - indicatorLines
	if win < 1 {
		win = 1
	}
	start = cursor - (win-1)/2
	if start < 0 {
		start = 0
	}
	if start+win > n {
		start = n - win
	}
	end = start + win
	if end > n {
		end = n
	}
	return start, end, start > 0, end < n
}

func (m Model) pickView() string {
	start, end, moreAbove, moreBelow := m.pickWindow()
	var sb strings.Builder
	sb.WriteString(m.st.title.Render(m.pickTitle) + "\n")
	if moreAbove {
		sb.WriteString(m.st.dim.Render(fmt.Sprintf("  ↑ %d more", start)) + "\n")
	}
	for i := start; i < end; i++ {
		opt := m.pickOptions[i]
		if i == m.pickCursor {
			sb.WriteString(m.st.select_.Render("> ") + m.st.select_.Render(opt) + "\n")
			continue
		}
		sb.WriteString("  " + opt + "\n")
	}
	if moreBelow {
		sb.WriteString(m.st.dim.Render(fmt.Sprintf("  ↓ %d more", len(m.pickOptions)-end)) + "\n")
	}
	sb.WriteString(m.st.dim.Render("enter: select  esc: back  q: quit"))
	return sb.String()
}

func (m Model) View() tea.View {
	v := tea.NewView(m.viewContent())
	v.AltScreen = true
	return v
}

func (m Model) viewContent() string {
	switch m.state {
	case stateList:
		help := m.st.dim.Render("enter: view  e: edit in $EDITOR  n: new  q: quit   tasks: " + fmt.Sprint(len(m.data.Tasks)))
		s := m.st.title.Render("Tasks") + "\n" + m.table.View() + "\n" + help
		if m.status != "" {
			s += "\n" + m.st.dim.Render(m.status)
		}
		if len(m.data.Issues) > 0 {
			s += "\n" + m.st.dim.Render(fmt.Sprintf("graph issues: %d (see lodo check)", len(m.data.Issues)))
		}
		return s
	case stateView:
		help := m.st.dim.Render("esc: back  e: edit  q: quit")
		return m.st.title.Render("Task") + "\n" + m.viewport.View() + "\n" + help
	case stateInvalid:
		help := m.st.dim.Render("e: re-edit  t: fix time-map  esc: discard  q: quit")
		title := m.status
		if title == "" {
			title = "Validation blocked save"
		}
		return m.st.err.Render(title) + "\n" + m.viewport.View() + "\n" + help
	case stateFixMap:
		var sb strings.Builder
		sb.WriteString(m.st.title.Render("Select time-map") + "\n")
		for i, opt := range m.fixOptions {
			cursor := "  "
			if i == m.fixCursor {
				cursor = m.st.select_.Render("> ")
				sb.WriteString(cursor + m.st.select_.Render(opt) + "\n")
				continue
			}
			sb.WriteString(cursor + opt + "\n")
		}
		sb.WriteString(m.st.dim.Render("enter: apply  esc: back"))
		return sb.String()
	case statePickSource, statePickPage:
		return m.pickView()
	case stateNewPageName:
		var sb strings.Builder
		sb.WriteString(m.st.title.Render("New task list") + "\n")
		sb.WriteString(m.pageField.View() + "\n")
		if m.status != "" {
			sb.WriteString(m.st.err.Render(m.status) + "\n")
		}
		sb.WriteString(m.st.dim.Render("enter: create  esc: back"))
		return sb.String()
	case stateSaving:
		return m.st.dim.Render(m.status)
	case stateReloadFailed:
		return m.st.err.Render("Save completed, but reload failed") + "\n" +
			m.st.dim.Render(m.status) + "\n" +
			m.st.dim.Render("r: retry reload  q: quit")
	default:
		return ""
	}
}
